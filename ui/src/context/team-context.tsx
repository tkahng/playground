// react context for TeamMemberState
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useNullableLocalStorage } from "@/hooks/use-local-storage";
import { TeamMember, TeamWithMember } from "@/schema.types";
import React, { createContext } from "react";

type TeamContextType = {
  team: TeamWithMember | null;
  teamMember: TeamMember | null;
  setTeam: (team: TeamWithMember | null) => void;
};

export const TeamContext = createContext<TeamContextType>({
  team: null,
  teamMember: null,
  setTeam: () => {
    throw new Error("setTeam function is not implemented");
  },
});

export const TeamProvider = ({ children }: { children: React.ReactNode }) => {
  const { user } = useAuthProvider();
  const [team, setTeam] = useNullableLocalStorage<TeamWithMember>(
    "currentTeamWithMember",
    null
  );
  const [teamMember, setTeamMember] = useNullableLocalStorage<TeamMember>(
    "currentTeamMember",
    null
  );
  const setTeamFunc = (team: TeamWithMember | null) => {
    setTeamMember(team?.member || null);
    setTeam(team);
  };
  // The saved team can still be the previous account's.
  const isOwn = !!user && teamMember?.user_id === user.user.id;
  return (
    <TeamContext.Provider
      value={{
        team: isOwn ? team : null,
        setTeam: setTeamFunc,
        teamMember: isOwn ? teamMember : null,
      }}
    >
      {children}
    </TeamContext.Provider>
  );
};
