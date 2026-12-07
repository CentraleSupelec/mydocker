import { Inject, Injectable } from "@angular/core";
import { TokenService } from "./token.service";
import { Router } from "@angular/router";
import { HttpClient, HttpHeaders } from "@angular/common/http";
import { timeout } from "rxjs/operators";
import { APP_CONFIG, IAppConfig } from "../../../app-config";
import { TokenOrigin } from "../interfaces/jwt-token";
import { OidcSecurityService } from "angular-auth-oidc-client";

@Injectable({
  providedIn: 'root'
})
export class AuthService {
  // The sign-out waits for the server at most this long before it drops the session anyway.
  private static readonly LOGOUT_TIME_BOX_MS = 3000;

  constructor(
    private tokenService: TokenService,
    private router: Router,
    private readonly httpClient: HttpClient,
    @Inject(APP_CONFIG) readonly config: IAppConfig,
    private readonly oidcSecurityService: OidcSecurityService,
  ) {
  }

  // Ends the session on the server first, with the token the tab holds (the renewed one in memory),
  // then drops it here and leaves the page. Leaving earlier would cancel the call, and a failed or
  // slow call never keeps the user signed in.
  public signOut(targetUrl?: string) {
    const token = this.tokenService.getToken();
    if (!token) {
      this.signOutLocally(targetUrl);
      return;
    }

    // The interceptors leave auth/ URLs alone: the header is set here.
    const headers = new HttpHeaders({ Authorization: `Bearer ${token.encodedToken}` });
    this.httpClient.post(`${this.config.back_url}auth/logout`, null, { headers })
      .pipe(timeout(AuthService.LOGOUT_TIME_BOX_MS))
      .subscribe({
        next: () => this.signOutLocally(targetUrl),
        error: () => this.signOutLocally(targetUrl),
      });
  }

  private signOutLocally(targetUrl?: string) {
    const tokenOrigin = this.tokenService.getToken()?.decodedToken.origin;
    this.tokenService.cleanStorage();
    if (targetUrl) {
      this.router.navigateByUrl(targetUrl);
    } else {
      switch (tokenOrigin) {
        case TokenOrigin.CAS:
          let params = new URLSearchParams();
          params.set("service", `${this.config.front_url}/login?preventAutoSignIn=true`);
          window.location.href = `${this.config.cas.logout_url}?${params.toString()}`;
          break;
        case TokenOrigin.OIDC:
          if (this.oidcSecurityService.isAuthenticated()) {
            this.oidcSecurityService.logoffAndRevokeTokens().subscribe();
          } else {
            this.oidcSecurityService.logoffLocal();
          }
          break;
        case TokenOrigin.MAGIC_LINK:
          localStorage.removeItem("access_token");
          sessionStorage.removeItem("access_token");
          this.router.navigate(['/login']);
          break;
      }
    }
  }
}
