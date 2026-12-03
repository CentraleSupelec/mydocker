import { HttpErrorResponse, HttpEvent, HttpHandler, HttpInterceptor, HttpRequest } from '@angular/common/http';
import { Inject, Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, Router } from '@angular/router';
import { Observable, throwError } from 'rxjs';
import { catchError } from 'rxjs/operators';
import { APP_CONFIG, IAppConfig } from "../../../app-config";
import { TokenService } from "./token.service";


@Injectable()
export class ForbiddenUnauthorizedInterceptor implements HttpInterceptor {
  private readonly backUrl: string;

  constructor(
    private readonly tokenService: TokenService,
    private readonly router: Router,
    @Inject(APP_CONFIG) config: IAppConfig
  ) {
    this.backUrl = config.back_url;
  }

  intercept(req: HttpRequest<any>, next: HttpHandler): Observable<HttpEvent<any>> {
    // don't override request if host is not admin-api
    if (!req.url.startsWith(this.backUrl)) {
      return next.handle(req);
    }

    // don't override admin-api authentication request
    if (req.url.startsWith(this.backUrl + 'auth/')) {
      return next.handle(req);
    }

    // add authorization header
    return next.handle(req).pipe(catchError((error) => this.handleAuthError(req, error)));
  }

  private handleAuthError(req: HttpRequest<any>, error: HttpErrorResponse): Observable<any> {
    // Handle your auth error or rethrow
    if (error.status === 403) {
      console.error('Vous n\'êtes pas autorisé à faire cette action');
    }
    if (error.status === 401 && this.wasSentWithCurrentToken(req)) {
      // The server refused the session: drop it. Only send the user to the login page when that
      // does not lose the page they came for.
      this.tokenService.cleanStorage();
      if (this.shouldRedirectToLogin()) {
        this.redirectToLogin();
      }
    }
    return throwError(error);
  }

  // A 401 only says the server refused the token the request carried. A request sent with no token
  // (polling after a sign-out) or with a token since replaced (signed in again) says nothing about
  // the session held now, so it must not end it. This also makes concurrent 401s act only once.
  private wasSentWithCurrentToken(req: HttpRequest<any>): boolean {
    const current = this.tokenService.getToken();
    const sent = req.headers.get('Authorization');
    return current !== null && sent !== null && sent === 'Bearer ' + current.encodedToken;
  }

  // Same shape as AuthGuard.checkLogin: the login page brings the user back to the page they were on.
  // Not to the sign-in pages themselves (/login, /loginAccept with its used ticket or code), and
  // without the LTI launch token: AutologinGuard would load that refused token again over the new
  // session, and the user would be signed out after every sign-in.
  private redirectToLogin(): void {
    const page = this.router.parseUrl(this.router.url);
    delete page.queryParams['idtoken'];
    const url = this.router.serializeUrl(page);
    const keepPage = url !== '/' && !url.startsWith('/login');
    this.router.navigate(['login'], keepPage ? { queryParams: { redirectTo: url } } : {});
  }

  private shouldRedirectToLogin(): boolean {
    // At startup, before the initial navigation: a navigation here would replace it, and the guards
    // of the address bar's page already send an anonymous user to the login page with redirectTo.
    if (!this.router.navigated && this.router.getCurrentNavigation() === null) {
      return false;
    }
    // The course access page works without a session and shows its form once the token is dropped.
    return !this.isOnCourseAccessLink();
  }

  private isOnCourseAccessLink(): boolean {
    let route: ActivatedRouteSnapshot | null = this.router.routerState.snapshot.root;
    while (route) {
      if (route.data['isMagicLink']) {
        return true;
      }
      route = route.firstChild;
    }
    return false;
  }
}
