import {createContext, useContext} from 'react';
import type {ThemeName} from './theme';

type ThemeCtx = {
  theme: ThemeName;
  /** 传 null = 跟随系统 */
  setTheme: (name: ThemeName | null) => void;
  /** 用户有没有显式选过（null = 跟随系统） */
  preference: ThemeName | null;
};

export const Ctx = createContext<ThemeCtx>({theme: 'light', setTheme: () => {}, preference: null});

export function useTheme(): ThemeCtx {
  return useContext(Ctx);
}

