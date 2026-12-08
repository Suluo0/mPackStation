import type {ComponentProps} from 'react';
import {BrowserRouter as Browser, MemoryRouter as Memory} from 'react-router-dom';
import {UrlPatchProvider} from '../app/UrlPatchProvider';

export function BrowserRouter({children,...props}:ComponentProps<typeof Browser>) {
  return <Browser {...props}><UrlPatchProvider>{children}</UrlPatchProvider></Browser>;
}
export function MemoryRouter({children,...props}:ComponentProps<typeof Memory>) {
  return <Memory {...props}><UrlPatchProvider>{children}</UrlPatchProvider></Memory>;
}
