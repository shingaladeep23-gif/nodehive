import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import { api, type Me } from "./api";

interface AuthState {
  me: Me | null; // null while loading
  refresh: () => Promise<void>;
  signout: () => Promise<void>;
}

const AuthContext = createContext<AuthState>({
  me: null,
  refresh: async () => {},
  signout: async () => {},
});

export function AuthProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me | null>(null);

  const refresh = useCallback(async () => {
    try {
      setMe(await api.get<Me>("/v1/me"));
    } catch {
      setMe({ authenticated: false });
    }
  }, []);

  const signout = useCallback(async () => {
    try {
      await api.post("/v1/auth/logout");
    } finally {
      setMe({ authenticated: false });
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return <AuthContext.Provider value={{ me, refresh, signout }}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  return useContext(AuthContext);
}
