import { Injectable, signal } from '@angular/core';

@Injectable({ providedIn: 'root' })
export class AccountSettings {
  public readonly emailRecovery = signal(false);

  public constructor() {
    void fetch('/account-settings.json', { cache: 'no-store', credentials: 'omit' })
      .then((response) => (response.ok ? response.json() : undefined))
      .then((config) => this.emailRecovery.set(config?.emailRecovery === true))
      .catch(() => {});
  }
}
