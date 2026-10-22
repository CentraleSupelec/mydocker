import { HttpErrorResponse, HttpEvent, HttpHandler, HttpInterceptor, HttpRequest } from '@angular/common/http';
import { Inject, Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, Router } from '@angular/router';
import { Observable, throwError } from 'rxjs';
import { catchError } from 'rxjs/operators';
import { APP_CONFIG, IAppConfig } from "../../../app-config";
import { TokenService } from "./token.service";
import { AuthService } from "./auth.service";


@Injectable()
export class ForbiddenUnauthorizedInterceptor implements HttpInterceptor {
  private readonly backUrl: string;

  constructor(
    private readonly tokenService: TokenService,
    private readonly authService: AuthService,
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
    return next.handle(req).pipe(catchError((error) => this.handleAuthError(error)));
  }

  private handleAuthError(error: HttpErrorResponse): Observable<any> {
    // Handle your auth error or rethrow
    if (error.status === 403) {
      console.error('Vous n\'êtes pas autorisé à faire cette action');
    }
    if (error.status === 401) {
      // The server refused the session: drop it. Only send the user to the login page when that
      // does not lose the page they came for.
      if (this.shouldRedirectToLogin()) {
        this.authService.signOut('/login');
      } else {
        this.tokenService.cleanStorage();
      }
    }
    return throwError(error);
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
