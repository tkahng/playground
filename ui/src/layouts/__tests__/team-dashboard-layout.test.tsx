import { Toaster } from "@/components/ui/sonner";
import { AuthContext, AuthProvider } from "@/context/auth-context";
import TeamNotification from "@/components/team-notification";
import { TeamProvider } from "@/context/team-context";
import TeamDashboardLayout from "@/layouts/team-dashboard-layout";
import type { TeamMember, UserInfoTokens } from "@/schema.types";
import { mockAuthContext, mockUserTokens } from "@/test/test-utils";
import {
  focusManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router";
import { act, cleanup, render, screen } from "@testing-library/react";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

type Reply = { status: number; body: unknown };
type Handler = () => Reply | Promise<Reply>;

// The API client keeps the fetch it finds when it is first imported.
const { network } = vi.hoisted(() => {
  const network: {
    requests: string[];
    handle: (route: string) => Promise<Response>;
  } = {
    requests: [],
    handle: async () => new Response(null, { status: 404 }),
  };
  const BaseRequest = globalThis.Request;
  globalThis.Request = class extends BaseRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      super(
        typeof input === "string" ? new URL(input, "http://localhost") : input,
        init,
      );
    }
  };
  globalThis.fetch = async (input, init) => {
    const request = new Request(input, init);
    const route = `${request.method} ${new URL(request.url).pathname}`;
    network.requests.push(route);
    return network.handle(route);
  };
  return { network };
});

const TICKET_MS = 55_000;
const userId = mockUserTokens.user.id;

let routes: Record<string, Handler>;
let streams: FakeEventSource[];

class FakeEventSource extends EventTarget {
  closed = false;
  constructor(readonly url: string) {
    super();
    streams.push(this);
  }
  close() {
    this.closed = true;
  }
}

const ok = (body: unknown): Reply => ({ status: 200, body });
const refused = (status: number, detail: string): Reply => ({
  status,
  body: { status, title: "Refused", detail },
});
const notAMember = () => refused(403, "team info not found");
const serverError = () => refused(500, "error getting team info");
const notSignedIn = () => refused(401, "you are not authenticated.");
const offline = () => Promise.reject(new TypeError("Failed to fetch"));

function teamInfo(slug: string, memberId: string, user = userId) {
  const member: TeamMember = {
    id: memberId,
    team_id: `team-${slug}`,
    user_id: user,
    role: "member",
    active: true,
    has_billing_access: false,
    last_selected_at: "2024-01-01T00:00:00Z",
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
  };
  const team = {
    id: `team-${slug}`,
    name: `Team ${slug}`,
    slug,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
  };
  return { team, member, user: mockUserTokens.user };
}

const teamRoute = (slug: string) => `GET /api/teams/slug/${slug}`;
const ticketRoute = (memberId: string) =>
  `POST /api/team-members/${memberId}/sse/ticket`;

/** Makes the user a member of the team, as the server sees it. */
function joinTeam(slug: string, memberId: string) {
  routes[teamRoute(slug)] = () => ok(teamInfo(slug, memberId));
  routes[ticketRoute(memberId)] = () => ok({ ticket: `ticket-${memberId}` });
}

function saveTeam(slug: string, memberId: string, user = userId) {
  const { team, member } = teamInfo(slug, memberId, user);
  localStorage.setItem(
    "currentTeamWithMember",
    JSON.stringify({ ...team, member }),
  );
  localStorage.setItem("currentTeamMember", JSON.stringify(member));
}

const savedTeamSlug = () =>
  JSON.parse(localStorage.getItem("currentTeamWithMember") ?? "null")?.slug ??
  null;
const savedMemberId = () =>
  JSON.parse(localStorage.getItem("currentTeamMember") ?? "null")?.id ?? null;

const count = (route: string) =>
  network.requests.filter((r) => r === route).length;

const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

/** Moves time on, then lets the replies that arrived take effect. */
async function wait(ms: number) {
  await advance(ms);
  for (let i = 0; i < 5; i++) await advance(1);
}

/** A reply that the test sends when it chooses to. */
function held() {
  let send!: (reply: Reply) => void;
  const reply = new Promise<Reply>((resolve) => (send = resolve));
  return { handler: () => reply, send };
}

async function open(path: string) {
  const root = createRootRoute({ component: Outlet });
  const teams = createRoute({
    getParentRoute: () => root,
    path: "/teams",
    component: () => <h1>Your teams</h1>,
  });
  const team = createRoute({
    getParentRoute: () => root,
    path: "/teams/$teamSlug",
    component: TeamDashboardLayout,
  });
  const dashboard = createRoute({
    getParentRoute: () => team,
    path: "/dashboard",
    component: () => <h1>Team page</h1>,
  });
  const router = createRouter({
    routeTree: root.addChildren([teams, team.addChildren([dashboard])]),
    history: createMemoryHistory({ initialEntries: [path] }),
  });
  const queryClient = new QueryClient();
  const app = (user: UserInfoTokens) => (
    <QueryClientProvider client={queryClient}>
      <AuthContext.Provider value={{ ...mockAuthContext, user }}>
        <TeamProvider>
          <RouterProvider router={router as never} />
        </TeamProvider>
      </AuthContext.Provider>
      <Toaster />
    </QueryClientProvider>
  );
  const view = render(app(mockUserTokens));
  await wait(100);
  return {
    path: () => router.state.location.pathname,
    async go(to: string) {
      act(() => router.history.push(to));
      await wait(100);
    },
    async setAccessToken(access_token: string) {
      view.rerender(
        app({
          ...mockUserTokens,
          tokens: { ...mockUserTokens.tokens, access_token },
        }),
      );
      await wait(100);
    },
  };
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.stubGlobal("EventSource", FakeEventSource);
  vi.stubGlobal("scrollTo", () => {});
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
  }));
  streams = [];
  routes = {};
  network.requests = [];
  network.handle = async (route) => {
    const handler = routes[route] ?? (() => ok({ data: [], meta: {}, count: 0 }));
    const { status, body } = await handler();
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  };
});

afterEach(() => {
  toast.dismiss();
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe("leaving a team while its page is open", () => {
  it("stops asking for tickets and sends the user to their teams", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    expect(screen.getByText("Team page")).toBeInTheDocument();
    expect(count(ticketRoute("member-1"))).toBe(1);

    routes[ticketRoute("member-1")] = notAMember;
    routes[teamRoute("acme")] = notAMember;
    await wait(TICKET_MS);

    expect(page.path()).toBe("/teams");
    expect(screen.getByText("Your teams")).toBeInTheDocument();
    expect(
      screen.getAllByText("You no longer have access to Team acme"),
    ).toHaveLength(1);
    expect(savedTeamSlug()).toBeNull();
    expect(savedMemberId()).toBeNull();
    expect(streams.every((s) => s.closed)).toBe(true);
    expect(count(ticketRoute("member-1"))).toBe(2);
    expect(count(teamRoute("acme"))).toBe(2);

    const sent = network.requests.length;
    await wait(10 * TICKET_MS);
    expect(network.requests).toHaveLength(sent);
  });

  it("clears the saved team if access was lost while the page was closed", async () => {
    saveTeam("acme", "member-1");
    routes[ticketRoute("member-1")] = notAMember;
    routes[teamRoute("acme")] = notAMember;
    const page = await open("/teams/acme/dashboard");

    expect(page.path()).toBe("/teams");
    expect(savedTeamSlug()).toBeNull();
    expect(
      screen.getAllByText("You no longer have access to Team acme"),
    ).toHaveLength(1);
    expect(count(teamRoute("acme"))).toBe(1);
  });

  it("keeps the team if the server still lists the user as a member", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = notAMember;
    await wait(TICKET_MS);
    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedTeamSlug()).toBe("acme");

    joinTeam("acme", "member-1");
    const sent = count(ticketRoute("member-1"));
    await wait(TICKET_MS);
    expect(count(ticketRoute("member-1"))).toBe(sent + 1);
  });
});

// The page keeps the user's role, and shows only what that role may do. An owner can change the
// role at any time, so the page asks again when the user comes back to it.
describe("coming back to an open team page", () => {
  /** Leaves the browser tab and comes back to it. */
  async function comeBack() {
    act(() => focusManager.setFocused(false));
    act(() => focusManager.setFocused(true));
    await wait(100);
  }
  afterEach(() => focusManager.setFocused(undefined));

  const savedRole = () =>
    JSON.parse(localStorage.getItem("currentTeamMember") ?? "null")?.role;

  it("takes over a role that was changed meanwhile", async () => {
    joinTeam("acme", "member-1");
    await open("/teams/acme/dashboard");
    expect(savedRole()).toBe("member");

    // An owner makes the user a guest.
    const { team, member, user } = teamInfo("acme", "member-1");
    routes[teamRoute("acme")] = () =>
      ok({ team, member: { ...member, role: "guest" }, user });
    await comeBack();

    expect(savedRole()).toBe("guest");
    expect(screen.getByText("Team page")).toBeInTheDocument();
  });

  it("keeps the page open if the team can't be loaded", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[teamRoute("acme")] = serverError;
    await comeBack();
    // Long enough for every retry.
    await wait(10_000);

    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedRole()).toBe("member");
  });
});

describe("failed requests that say nothing about access", () => {
  it.each([
    ["network errors", offline],
    ["server errors", serverError],
  ])("keeps the team and keeps trying after %s", async (_, fail) => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = fail;
    routes[teamRoute("acme")] = fail;
    await wait(3 * TICKET_MS);

    expect(count(ticketRoute("member-1"))).toBe(4);
    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(screen.getByText("Team page")).toBeInTheDocument();
    expect(savedTeamSlug()).toBe("acme");
    expect(savedMemberId()).toBe("member-1");
  });

  it("keeps a saved team open if it can't be loaded again", async () => {
    saveTeam("acme", "member-1");
    routes[teamRoute("acme")] = serverError;
    routes[ticketRoute("member-1")] = serverError;
    const page = await open("/teams/acme/dashboard");
    await wait(TICKET_MS);

    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedTeamSlug()).toBe("acme");
    expect(count(ticketRoute("member-1"))).toBe(2);
  });

  it("goes back to the teams page if a new team can't be loaded", async () => {
    saveTeam("acme", "member-1");
    routes[teamRoute("other")] = serverError;
    const page = await open("/teams/other/dashboard");
    await wait(10_000);

    expect(page.path()).toBe("/teams");
    expect(savedTeamSlug()).toBe("acme");
    expect(screen.getAllByText("Could not load the team")).toHaveLength(1);
  });

  it("only repeats the team check until it gets an answer", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = notAMember;
    routes[teamRoute("acme")] = offline;
    await wait(3 * TICKET_MS);
    expect(count(ticketRoute("member-1"))).toBe(2);
    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedTeamSlug()).toBe("acme");

    routes[teamRoute("acme")] = notAMember;
    await wait(2 * TICKET_MS);
    expect(count(ticketRoute("member-1"))).toBe(2);
    expect(page.path()).toBe("/teams");
    expect(savedTeamSlug()).toBeNull();
  });

  it("treats an expired sign-in as a sign-in problem", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = notSignedIn;
    routes[teamRoute("acme")] = notSignedIn;
    await wait(5 * TICKET_MS);

    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedTeamSlug()).toBe("acme");
    expect(screen.queryByText(/no longer have access/)).toBeNull();
    expect(count(ticketRoute("member-1"))).toBeGreaterThan(3);
    // The first load, then one check with its retries.
    expect(count(teamRoute("acme"))).toBe(5);

    joinTeam("acme", "member-1");
    const sent = count(ticketRoute("member-1"));
    await page.setAccessToken("new-access-token");
    expect(count(ticketRoute("member-1"))).toBe(sent + 1);
  });
});

describe("joining a team again", () => {
  it("moves an open page to the new membership", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = () =>
      refused(401, "unauthorized at middleware");
    joinTeam("acme", "member-2");
    await wait(TICKET_MS);

    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(savedMemberId()).toBe("member-2");
    expect(streams.filter((s) => !s.closed).map((s) => s.url)).toEqual([
      "/api/team-members/member-2/sse?ticket=ticket-member-2",
    ]);
    expect(streams.map((s) => s.url)).not.toContain(
      "/api/team-members/member-2/sse?ticket=ticket-member-1",
    );
    const sent = count(ticketRoute("member-1"));
    await wait(2 * TICKET_MS);
    expect(count(ticketRoute("member-1"))).toBe(sent);
    expect(count(ticketRoute("member-2"))).toBe(3);
  });

  it("opens the team again after the user was sent away", async () => {
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");
    routes[ticketRoute("member-1")] = notAMember;
    routes[teamRoute("acme")] = notAMember;
    await wait(TICKET_MS);
    expect(page.path()).toBe("/teams");

    joinTeam("acme", "member-2");
    await page.go("/teams/acme/dashboard");
    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(screen.getByText("Team page")).toBeInTheDocument();
    expect(savedMemberId()).toBe("member-2");
    await wait(TICKET_MS);
    expect(count(ticketRoute("member-2"))).toBe(2);
    expect(count(ticketRoute("member-1"))).toBe(2);
  });
});

describe("switching teams and accounts", () => {
  it.each([
    ["ticket", ticketRoute("member-1")],
    ["team", teamRoute("acme")],
  ])("ignores a late %s reply for the previous team", async (_, route) => {
    joinTeam("acme", "member-1");
    joinTeam("other", "member-9");
    const page = await open("/teams/acme/dashboard");
    const late = held();
    routes[ticketRoute("member-1")] = notAMember;
    routes[teamRoute("acme")] = notAMember;
    routes[route] = late.handler;
    await wait(TICKET_MS);
    expect(count(route)).toBe(2);

    await page.go("/teams/other/dashboard");
    expect(savedTeamSlug()).toBe("other");
    late.send(notAMember());
    await wait(100);

    expect(page.path()).toBe("/teams/other/dashboard");
    expect(savedTeamSlug()).toBe("other");
    expect(savedMemberId()).toBe("member-9");
    expect(screen.queryByText(/access/)).toBeNull();
    await wait(TICKET_MS);
    expect(count(ticketRoute("member-9"))).toBe(2);
    expect(count(ticketRoute("member-1"))).toBe(2);
  });

  it("doesn't replace the current team when the previous one loads late", async () => {
    joinTeam("other", "member-9");
    const late = held();
    routes[teamRoute("acme")] = late.handler;
    const page = await open("/teams/acme/dashboard");
    await page.go("/teams/other/dashboard");
    late.send(ok(teamInfo("acme", "member-1")));
    await wait(100);

    expect(savedTeamSlug()).toBe("other");
    expect(savedMemberId()).toBe("member-9");
  });

  it("keeps the saved team when another team can't be opened", async () => {
    saveTeam("acme", "member-1");
    routes[teamRoute("other")] = notAMember;
    const page = await open("/teams/other/dashboard");

    expect(page.path()).toBe("/teams");
    expect(savedTeamSlug()).toBe("acme");
    expect(
      screen.getAllByText("You don't have access to this team"),
    ).toHaveLength(1);
    expect(count(ticketRoute("member-1"))).toBe(0);
  });

  it("opens the user's own team when another account's team is saved", async () => {
    saveTeam("acme", "member-5", "user-2");
    joinTeam("acme", "member-1");
    const page = await open("/teams/acme/dashboard");

    expect(page.path()).toBe("/teams/acme/dashboard");
    expect(screen.getByText("Team page")).toBeInTheDocument();
    expect(savedMemberId()).toBe("member-1");
    expect(count(ticketRoute("member-5"))).toBe(0);
    expect(screen.queryByText(/access/)).toBeNull();
  });
});

// An open team page asks for a new notification ticket every 55 seconds. After the session has
// ended it must stop, or every forgotten tab would send refused requests forever.
//
// Unlike the tests above, this one uses the real AuthProvider, because the sign-out has to
// travel from the refused renewal to the notifications.
describe("an expired sign-in", () => {
  it("stops asking for tickets once the server refuses to renew it", async () => {
    // The user is signed in, with an access token that works for 90 more seconds.
    const claims = { user_id: userId, exp: Math.floor(Date.now() / 1000) + 90 };
    localStorage.setItem(
      "currentUser",
      JSON.stringify({
        ...mockUserTokens,
        tokens: {
          ...mockUserTokens.tokens,
          access_token: `e30.${btoa(JSON.stringify(claims))}.sig`,
        },
      }),
    );
    joinTeam("acme", "member-1");
    saveTeam("acme", "member-1");

    // The session has ended on the server, but the page doesn't know that yet.
    const renewRoute = "POST /api/auth/refresh-token";
    routes[renewRoute] = () => refused(401, "Invalid refresh token");

    render(
      <QueryClientProvider client={new QueryClient()}>
        <AuthProvider>
          <TeamProvider>
            <TeamNotification />
          </TeamProvider>
        </AuthProvider>
      </QueryClientProvider>,
    );
    await wait(100);
    expect(count(ticketRoute("member-1"))).toBe(1);

    // The computer slept past the end of the token, so the next ticket request is refused. The
    // page tries to renew once, and then signs the user out.
    vi.setSystemTime(Date.now() + 3_600_000);
    routes[ticketRoute("member-1")] = notSignedIn;
    await wait(TICKET_MS);
    expect(count(renewRoute)).toBe(1);
    expect(localStorage.getItem("currentUser")).toBeNull();

    // Time for ten more tickets passes, and nothing is sent.
    const sent = network.requests.length;
    await wait(10 * TICKET_MS);
    expect(network.requests).toHaveLength(sent);
  });
});

// The live connection gets a new ticket every 55 seconds, and the server can close it at any time.
// The page must keep getting notifications through both.
describe("live team notifications", () => {
  const event = (name: string, data?: unknown) =>
    new MessageEvent(name, { data: JSON.stringify(data) });
  const emit = async (stream: FakeEventSource, e: Event) => {
    act(() => void stream.dispatchEvent(e));
    await wait(1);
  };
  const newMember = event("new_team_member", {
    notification: { title: "Someone joined", body: "Say hello" },
  });
  const current = () => streams.find((s) => !s.closed)!;

  it("keeps listening after the ticket is renewed", async () => {
    joinTeam("acme", "member-1");
    await open("/teams/acme/dashboard");
    await emit(current(), new Event("open"));

    // The next ticket opens a new connection.
    const first = current();
    routes[ticketRoute("member-1")] = () => ok({ ticket: "ticket-2" });
    await wait(TICKET_MS);
    expect(current()).not.toBe(first);
    await emit(current(), new Event("open"));

    await emit(current(), newMember);
    expect(screen.getByText("Someone joined")).toBeInTheDocument();
  });

  it("loads missed notifications when the browser connects again", async () => {
    const list = "GET /api/team-members/member-1/notifications";
    joinTeam("acme", "member-1");
    await open("/teams/acme/dashboard");
    await emit(current(), new Event("open"));
    const before = network.requests.filter((r) => r.startsWith(list)).length;

    // The server closed the connection. The browser opens it again with the same ticket.
    await emit(current(), new Event("error"));
    await emit(current(), new Event("open"));
    expect(
      network.requests.filter((r) => r.startsWith(list)).length,
    ).toBeGreaterThan(before);
  });
});
