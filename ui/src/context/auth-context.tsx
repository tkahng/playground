import { refreshToken, signIn, signUp as signUpApi } from "@/lib/api";
import {
  getSession,
  keepSessionFresh,
  loadSession,
  renewSession,
  setSession,
  subscribeToSession,
} from "@/lib/session";
import { SigninInput, SignupInput, UserInfoTokens } from "@/schema.types";
import { useQueryClient } from "@tanstack/react-query";
import React from "react";

export interface AuthContextType {
  user: UserInfoTokens | null;
  // setUser: (user: UserInfoTokens | null) => void;
  signUp: (args: SignupInput) => Promise<UserInfoTokens>;
  login: (args: SigninInput) => Promise<UserInfoTokens>;
  logout: () => Promise<void>;
  checkAuth: (refreshToken?: string) => Promise<void>;
  getOrRefreshToken: (token?: string) => Promise<UserInfoTokens>;
}

export const AuthContext = React.createContext<AuthContextType>({
  user: null,
  // setUser: () => {},
  signUp: async () => {
    throw new Error("Not implemented");
  },
  login: async () => {
    throw new Error("Not implemented");
  },
  logout: async () => {
    throw new Error("Not implemented");
  },
  getOrRefreshToken: async () => {
    throw new Error("Not implemented");
  },
  checkAuth: async () => {
    throw new Error("Not implemented");
  },
});

export const AuthProvider: React.FC<{
  children: React.ReactNode;
}> = ({ children }) => {
  // Loads the saved sign-in before the first render uses it.
  React.useState(loadSession);
  const user = React.useSyncExternalStore(subscribeToSession, getSession);
  React.useEffect(() => keepSessionFresh(), []);
  const queryClient = useQueryClient();
  // Not every query key contains the user, so the next account could get this one's data.
  React.useEffect(() => {
    let userId = getSession()?.user.id;
    return subscribeToSession(() => {
      const nextId = getSession()?.user.id;
      if (userId && userId !== nextId) queryClient.removeQueries();
      userId = nextId;
    });
  }, [queryClient]);

  const signUp2 = async (args: SignupInput): Promise<UserInfoTokens> => {
    const data = await signUpApi(args);
    setSession(data);
    return data;
  };
  const login = async (args: SigninInput): Promise<UserInfoTokens> => {
    const data = await signIn(args);
    setSession(data);
    return data;
  };
  const logout = async () => {
    setSession(null);
  };
  /** Renews the session, or signs in with the refresh token of a new one. */
  const getOrRefreshToken = async (token?: string) => {
    if (!token) return renewSession();
    const data = await refreshToken({ refresh_token: token });
    setSession(data);
    return data;
  };
  const checkAuth = async (token?: string) => {
    await getOrRefreshToken(token);
  };

  return (
    <AuthContext.Provider
      value={{
        user,
        signUp: signUp2,
        login,
        logout,
        checkAuth,
        getOrRefreshToken,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};
