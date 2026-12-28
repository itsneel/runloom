import { inject, Injectable } from '@angular/core';
import { HttpClient, HttpErrorResponse, type HttpInterceptorFn } from '@angular/common/http';
import { AuthService, injectDialogs } from '@runloom/studio-platform';
import { catchError, firstValueFrom, from, switchMap } from 'rxjs';

// Service accounts and membership forms use AuthService.request directly.
// Send these writes through the same interceptor as the federated HttpClient forms.
@Injectable()
export class StudioAuthService extends AuthService {
  private readonly http = inject(HttpClient);

  public override async request<T>(path: string, body?: unknown, method?: string): Promise<T> {
    const verb = method || (body === undefined ? 'GET' : 'POST');
    if (!isStudioWrite(verb, path)) return super.request<T>(path, body, method);
    try {
      return await firstValueFrom(this.http.request<T>(verb, path, { body }));
    } catch (error) {
      if (error instanceof HttpErrorResponse) {
        throw new Error(error.error?.detail || error.error?.error || error.message);
      }
      throw error;
    }
  }
}

function isStudioWrite(method: string, url: string): boolean {
  return url.startsWith('/api/v1/studio/') && ['POST', 'PATCH', 'PUT', 'DELETE'].includes(method);
}

function challenge(error: HttpErrorResponse): string | undefined {
  if (error.status !== 403) return;
  let body = error.error;
  if (typeof body === 'string') {
    try {
      body = JSON.parse(body);
    } catch {
      return;
    }
  }
  if (body?.code === 'mfa_required' && typeof body.step_up_acr === 'string')
    return body.step_up_acr;
  return;
}

interface Verification {
  nonce: string;
  subject: string;
  token: string;
  exp: number;
}

function verifyInPopup(acr: string): Promise<Verification | undefined> {
  const nonce = crypto.randomUUID();
  const url = new URL('/', window.location.origin);
  url.searchParams.set('verify', nonce);
  url.searchParams.set('acr', acr);
  const popup = window.open(url.href, '_blank', 'popup,width=530,height=720');
  if (!popup) throw new Error('Allow pop-ups for Studio and try again.');
  return new Promise((resolve) => {
    function receive(event: MessageEvent<Verification>): void {
      if (
        event.origin === window.location.origin &&
        event.source === popup &&
        event.data?.nonce === nonce
      ) {
        finish(event.data);
      }
    }

    function finish(result?: Verification): void {
      window.removeEventListener('message', receive);
      clearInterval(poll);
      clearTimeout(timeout);
      popup?.close();
      resolve(result);
    }
    window.addEventListener('message', receive);
    const poll = setInterval(() => {
      if (popup.closed) finish();
    }, 500);
    const timeout = setTimeout(() => finish(), 5 * 60 * 1000);
  });
}

@Injectable({ providedIn: 'root' })
export class StepUp {
  private readonly auth = inject(AuthService);
  private readonly dialogs = injectDialogs();
  private verified?: Verification;
  private active = false;

  public cached(): string | undefined {
    if (
      this.verified &&
      this.verified.subject === this.auth.profile()?.user.id &&
      this.verified.exp * 1000 > Date.now() + 5000
    )
      return this.verified.token;
    this.verified = undefined;
    return;
  }

  public captureContext(): () => boolean {
    const id = this.auth.profile()?.user.id;
    const team = this.auth.teamId();
    const org = this.auth.organizationId();
    const href = window.location.href;

    return () =>
      !!id &&
      this.auth.profile()?.user.id === id &&
      this.auth.teamId() === team &&
      this.auth.organizationId() === org &&
      window.location.href === href;
  }

  public async confirm(acr: string, current: () => boolean): Promise<string> {
    if (this.active) throw new Error('Finish the current verification first.');
    this.verified = undefined;
    this.active = true;
    try {
      if (
        !current() ||
        !(await this.dialogs.confirm(
          'This action requires recent multi-factor authentication. Verify with Keycloak in a new window, then return here to confirm.',
          { title: 'Verify your identity', confirmText: 'Verify with Keycloak' },
        ))
      )
        throw new Error('Verification cancelled.');
      const result = await verifyInPopup(acr);
      if (
        !current() ||
        !result?.token ||
        result.subject !== this.auth.profile()?.user.id ||
        !(result.exp * 1000 > Date.now())
      ) {
        throw new Error('Verification failed. Sign in with the same account and try again.');
      }
      if (
        !(await this.dialogs.confirm(
          'Your identity has been verified. Continue with the original request?',
          { title: 'Confirm action', confirmText: 'Continue' },
        )) ||
        !current() ||
        result.exp * 1000 <= Date.now()
      )
        throw new Error('Action cancelled.');
      this.verified = result;
      return result.token;
    } finally {
      this.active = false;
    }
  }
}

export const stepUpInterceptor: HttpInterceptorFn = (request, next) => {
  if (!isStudioWrite(request.method, request.url)) return next(request);
  const step = inject(StepUp);

  const verified = (token: string, body: unknown = request.body) =>
    request.clone({ body, setHeaders: { Authorization: 'Bearer ' + token } });
  const cached = step.cached();
  const current = step.captureContext();
  // Capture the submitted JSON before the network round trip. Do not copy file uploads.
  const body = request.body;
  const pending =
    Array.isArray(body) || Object.prototype.toString.call(body) === '[object Object]'
      ? structuredClone(body)
      : body;
  return next(cached ? verified(cached) : request).pipe(
    catchError((error: HttpErrorResponse) => {
      const acr = challenge(error);
      if (!acr) throw error;
      return from(step.confirm(acr, current)).pipe(
        catchError((failure: Error) => {
          throw new HttpErrorResponse({ status: 403, error: { detail: failure.message } });
        }),
        switchMap((token) => next(verified(token, pending))),
      );
    }),
  );
};
