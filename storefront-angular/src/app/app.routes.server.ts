import { inject } from '@angular/core';
import { PrerenderFallback, RenderMode, ServerRoute } from '@angular/ssr';
import { API_BASE_URL, prerenderApiOrDefault } from './api-config';

/**
 * Which pages are turned into full HTML at build time (`ng build`), so search engines and AI
 * crawlers read the content without running JavaScript.
 *
 *  - Home, services and every product page: prerendered from the live API.
 *  - Cart, account and admin: personal or staff-only, so they stay browser-rendered
 *    (index.csr.html) and are never indexed.
 *  - A product added after the build is still reachable: it falls back to browser rendering
 *    until the next build.
 */
export const serverRoutes: ServerRoute[] = [
  { path: '', renderMode: RenderMode.Prerender },
  { path: 'services', renderMode: RenderMode.Prerender },
  {
    path: 'products/:id',
    renderMode: RenderMode.Prerender,
    fallback: PrerenderFallback.Client,
    async getPrerenderParams() {
      let base = prerenderApiOrDefault();
      try {
        base = inject(API_BASE_URL);
      } catch {
        // Not in an injection context: keep the environment / default address.
      }
      try {
        const response = await fetch(`${base}/api/products`, {
          signal: AbortSignal.timeout(10_000),
        });
        if (!response.ok) {
          throw new Error(`HTTP ${response.status}`);
        }
        const products = (await response.json()) as { id: string }[] | null;
        return (products ?? []).map((product) => ({ id: product.id }));
      } catch (error) {
        console.warn(
          `Product pages were not prerendered: the MMS API at ${base} could not be reached (${String(error)}). ` +
            'They will render in the browser. Start the API or set MMS_PRERENDER_API_URL, then build again.',
        );
        return [];
      }
    },
  },
  { path: 'cart', renderMode: RenderMode.Client },
  { path: 'account', renderMode: RenderMode.Client },
  { path: 'admin', renderMode: RenderMode.Client },
  { path: '**', renderMode: RenderMode.Client },
];
