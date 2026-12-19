import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideHttpClient, withFetch } from '@angular/common/http';
import {
  provideClientHydration,
  withEventReplay,
  withHttpTransferCacheOptions,
} from '@angular/platform-browser';
import { provideRouter, withInMemoryScrolling } from '@angular/router';
import { routes } from './app.routes';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideHttpClient(withFetch()),
    // Prerendered pages are hydrated (reused) instead of being thrown away and redrawn.
    provideClientHydration(
      withEventReplay(),
      // Only the public catalogue lists are carried from the prerendered HTML into the page.
      // Everything else (product detail, prices at checkout, carts, accounts) is always live.
      withHttpTransferCacheOptions({
        filter: (request) => /\/api\/(products|categories)(\?.*)?$/.test(request.url),
      }),
    ),
    provideRouter(
      routes,
      // New pages open at the top; back/forward restores the previous position.
      withInMemoryScrolling({ scrollPositionRestoration: 'enabled', anchorScrolling: 'enabled' }),
    ),
  ],
};
