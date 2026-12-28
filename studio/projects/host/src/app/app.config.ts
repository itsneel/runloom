import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { stepUpInterceptor, StudioAuthService } from './core/api/step-up';
import { AuthService, authInterceptor } from '@runloom/studio-platform';
import { provideRouter, withDisabledInitialNavigation, withRouterConfig } from '@angular/router';
import { routes } from './routing/app.routes';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    { provide: AuthService, useClass: StudioAuthService },
    provideHttpClient(withInterceptors([authInterceptor, stepUpInterceptor])),
    // Process the OIDC callback before redirects can rewrite its URL/query string.
    provideRouter(
      routes,
      withDisabledInitialNavigation(),
      withRouterConfig({ canceledNavigationResolution: 'computed' }),
    ),
  ],
};
