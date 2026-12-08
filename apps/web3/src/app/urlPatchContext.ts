import {createContext} from 'react';
import type {UrlPatch} from './urlPatchQueue';

export type PatchUrl = (patch:UrlPatch, options?:{push?:boolean})=>void;
export const UrlPatchContext=createContext<PatchUrl|null>(null);

export type UrlPending = {
  isPending:()=>boolean;
  whenSettled:(listener:()=>void)=>()=>void;
};
// Standalone grids also work without owning a router.
export const UrlPendingContext=createContext<UrlPending>({
  isPending:()=>false,
  whenSettled:listener=>{listener();return ()=>{};},
});
