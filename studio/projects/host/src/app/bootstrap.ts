import { bootstrapApplication } from '@angular/platform-browser';
import { appConfig } from './app.config';
import { Shell } from './layout/shell/shell.component';
import { FEDERATION, type Federation } from './core/federation/remote-loader.service';

export function bootstrap(runtime: Federation) {
  return bootstrapApplication(Shell, {
    ...appConfig,
    providers: [...appConfig.providers, { provide: FEDERATION, useValue: runtime }],
  });
}
