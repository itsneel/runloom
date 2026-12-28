import { bootstrapApplication } from '@angular/platform-browser';
import { appConfig } from './app.config';
import { Shell } from './layout/shell/shell.component';
import { FEDERATION, type Federation } from './core/federation/remote-loader.service';

export function bootstrap(runtime: Federation) {
  const query = new URLSearchParams(window.location.search);
  const nonce = query.get('verify');
  const acr = query.get('acr');
  if (window.opener && nonce && acr && window.location.pathname === '/') {
    return import('./core/api/verification-window').then((module) =>
      module.verificationWindow(nonce, acr),
    );
  }
  return bootstrapApplication(Shell, {
    ...appConfig,
    providers: [...appConfig.providers, { provide: FEDERATION, useValue: runtime }],
  });
}
