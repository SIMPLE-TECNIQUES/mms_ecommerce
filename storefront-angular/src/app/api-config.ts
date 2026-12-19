import { DOCUMENT } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { InjectionToken, inject } from '@angular/core';
import { IS_BROWSER } from './platform';

const DEFAULT_API_BASE_URL = 'http://127.0.0.1:8080';

/**
 * Backend API origin, injected with `inject(API_BASE_URL)`. Set it per environment in
 * src/index.html:
 *   <meta name="mms-api-base-url" content="https://api.example.com" />
 * Leave the content empty for local development (http://127.0.0.1:8080).
 * Use "/" (same origin) when the API is served behind the same domain via a reverse proxy.
 *
 * While pages are prerendered at build time (`ng build`), the API is called from Node.js. Set the
 * MMS_PRERENDER_API_URL environment variable for the build when the API is not reachable at the
 * address above (for example when the meta tag is "/"). If the API cannot be reached at all, the
 * build still succeeds: pages are prerendered without catalogue data and load it in the browser.
 */
export const API_BASE_URL = new InjectionToken<string>('MMS API base URL', {
  providedIn: 'root',
  factory: () => resolveApiBaseUrl(inject(DOCUMENT)),
});

/** The api base as written in index.html, before any build-time override. */
export function publicApiBaseUrl(doc: Document): string {
  const configured = doc
    .querySelector<HTMLMetaElement>('meta[name="mms-api-base-url"]')
    ?.getAttribute('content')
    ?.trim();

  if (!configured) {
    return DEFAULT_API_BASE_URL;
  }
  if (configured === '/') {
    // Same origin. An absolute URL keeps prerendered responses reusable in the browser.
    return IS_BROWSER ? location.origin : siteOrigin(doc);
  }
  return configured.replace(/\/+$/, '');
}

function resolveApiBaseUrl(doc: Document): string {
  if (!IS_BROWSER) {
    const override = prerenderApiUrl();
    if (override) {
      return override;
    }
    const configured = publicApiBaseUrl(doc);
    return configured.startsWith('http') ? configured : DEFAULT_API_BASE_URL;
  }
  return publicApiBaseUrl(doc);
}

/** MMS_PRERENDER_API_URL from the build environment (Node.js only). */
export function prerenderApiUrl(): string {
  const env = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env;
  return (env?.['MMS_PRERENDER_API_URL'] || '').trim().replace(/\/+$/, '');
}

export function prerenderApiOrDefault(): string {
  return prerenderApiUrl() || DEFAULT_API_BASE_URL;
}

function siteOrigin(doc: Document): string {
  const configured = doc
    .querySelector<HTMLMetaElement>('meta[name="mms-site-origin"]')
    ?.getAttribute('content')
    ?.trim();
  return (configured || DEFAULT_API_BASE_URL).replace(/\/+$/, '');
}

/**
 * Turns an HTTP error into a message staff or customers can act on, instead of reporting every
 * failure as "backend not running".
 */
export function describeApiError(error: unknown, action: string): string {
  if (!(error instanceof HttpErrorResponse)) {
    return `Could not ${action}. Please try again.`;
  }

  const serverMessage =
    typeof error.error === 'object' && error.error && typeof error.error.error === 'string'
      ? (error.error.error as string)
      : '';

  switch (error.status) {
    case 0:
      return `Could not ${action}: the MMS API is not reachable. Check that the backend is running.`;
    case 401:
      return serverMessage
        ? `Sign-in needed: ${serverMessage}.`
        : 'Sign-in needed: sign in with an authorized Google account.';
    case 403:
      return serverMessage
        ? `Not allowed: ${serverMessage}.`
        : 'Not allowed: your account does not have permission for this action.';
    case 404:
      return serverMessage ? `Not found: ${serverMessage}.` : `Could not ${action}: record not found.`;
    case 400:
    case 409:
    case 413:
      return serverMessage ? `Could not ${action}: ${serverMessage}.` : `Could not ${action}: request was rejected.`;
    case 502:
      return serverMessage ? `Could not ${action}: ${serverMessage}.` : `Could not ${action}: the payment gateway reported an error.`;
    case 503:
      return serverMessage ? `Could not ${action}: ${serverMessage}.` : `Could not ${action}: the service is not available.`;
    default:
      return `Could not ${action}: the server reported an error (${error.status}).`;
  }
}
