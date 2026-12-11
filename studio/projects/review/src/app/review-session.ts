import Keycloak from "keycloak-js";

export class ReviewSession {
  private client?: Keycloak;
  reviewGroup = "";
  async signIn() {
    const response = await fetch("/api/v1/auth/config", { cache: "no-store" });
    if (!response.ok) throw new Error("Sign-in configuration is unavailable.");
    this.client = new Keycloak(await response.json());
    await this.client.init({
      onLoad: "login-required",
      pkceMethod: "S256",
      checkLoginIframe: false,
    });
  }
  get accountUrl(): string | undefined {
    return this.client?.createAccountUrl({
      redirectUri: new URL("/review/", location.origin).href,
    });
  }
  async signOut() {
    await this.client?.logout({
      redirectUri: new URL("/review/", location.origin).href,
    });
  }
  async call<T>(path: string, method = "GET", body?: unknown): Promise<T> {
    if (!this.client?.authenticated) throw new Error("Sign in to continue.");
    await this.client.updateToken(30);
    const response = await fetch("/api/v1/review/" + path, {
      method,
      cache: "no-store",
      headers: {
        ...(this.reviewGroup ? { "X-Runloom-Review-Group": this.reviewGroup } : {}),
        Authorization: "Bearer " + this.client.token,
        ...(body instanceof File
          ? {
              "Content-Disposition":
                "attachment; filename*=UTF-8''" + encodeURIComponent(body.name),
            }
          : {}),
        "Content-Type":
          body instanceof File
            ? "application/octet-stream"
            : "application/json",
      },
      body:
        body instanceof File
          ? body
          : body === undefined
            ? undefined
            : JSON.stringify(body),
    });
    if (!response.ok) {
      const problem = await response.json().catch(() => ({}));
      throw new Error(
        problem.detail ||
          problem.error ||
          "The request failed (" + response.status + ").",
      );
    }
    return response.json();
  }
}
