import { DOCUMENT } from '@angular/common';
import { HTTP_TRANSFER_CACHE_ORIGIN_MAP } from '@angular/common/http';
import { ApplicationConfig, inject, mergeApplicationConfig } from '@angular/core';
import { provideServerRendering, withRoutes } from '@angular/ssr';
import { API_BASE_URL, publicApiBaseUrl } from './api-config';
import { appConfig } from './app.config';
import { serverRoutes } from './app.routes.server';

const serverConfig: ApplicationConfig = {
  providers: [
    provideServerRendering(withRoutes(serverRoutes)),
    {
      // The build may reach the API at a different address (MMS_PRERENDER_API_URL) than
      // browsers do. Record prerendered responses under the browser address so the page can
      // reuse them instead of fetching again while it starts.
      provide: HTTP_TRANSFER_CACHE_ORIGIN_MAP,
      useFactory: () => {
        const internal = originOf(inject(API_BASE_URL));
        const publicOrigin = originOf(publicApiBaseUrl(inject(DOCUMENT)));
        return internal && publicOrigin && internal !== publicOrigin
          ? { [internal]: publicOrigin }
          : {};
      },
    },
  ],
};

function originOf(url: string): string {
  try {
    return new URL(url).origin;
  } catch {
    return '';
  }
}

export const config = mergeApplicationConfig(appConfig, serverConfig);
