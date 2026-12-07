import { Injectable } from '@angular/core';
import { Observable, of, ReplaySubject, Subject } from "rxjs";
import { LocalStorageService } from "../../utils/services/local-storage.service";
import { NgxPermissionsService } from "ngx-permissions";
import { UserMeService } from "./user-me.service";
import { IJWTToken } from "../interfaces/jwt-token";
import { JwtHelperService } from "@auth0/angular-jwt";
import { catchError, map, tap } from "rxjs/operators";
import { HttpErrorResponse } from "@angular/common/http";

@Injectable({
  providedIn: 'root'
})
export class TokenService {
  private readonly localStorageTokenKey = 'token';
  private tokenSubject: Subject<IJWTToken | null> = new ReplaySubject<IJWTToken | null>(1);
  private readonly jwtHelper: JwtHelperService = new JwtHelperService();
  private token: IJWTToken | null = null;

  constructor(
    private readonly storageService: LocalStorageService,
    private readonly permissionsService: NgxPermissionsService,
    private readonly userMeService: UserMeService,
  ) {
  }

  get tokenChanges$(): Subject<IJWTToken | null> {
    return this.tokenSubject;
  }

  signInFromStorage(): Observable<IJWTToken | null> {
    const savedToken = this.storageService.get(this.localStorageTokenKey);
    if (this.token) {  // if already loaded do nothing
      return of(null);
    } else {
      return this.loadToken(savedToken);
    }
  }

  // Only the server judges the session, with its own clock: a held token counts until the server
  // refuses it (a 401 drops it, see ForbiddenUnauthorizedInterceptor).
  isSignedIn(): boolean {
    return this.token !== null;
  }

  getToken(): IJWTToken | null {
    return this.token;
  }

  loadToken(encodedToken: string | null | undefined): Observable<IJWTToken | null> {
    if (encodedToken == null) {
      return of(null);
    }

    let decodedToken;
    try {
      decodedToken = this.jwtHelper.decodeToken(encodedToken);
    } catch (e) {
      console.warn('cannot decode jwtToken');
      this.cleanStorage();
      return of(null);
    }

    const expirationDate = new Date(0);
    expirationDate.setUTCSeconds(decodedToken.exp);

    const token = {
      encodedToken,
      decodedToken,
      expirationDate,
    };
    this.token = token;
    this.storageService.set(this.localStorageTokenKey, encodedToken);
    return this.reloadPermissions()
      .pipe(
        catchError((err) => {
          if (err instanceof HttpErrorResponse) {
            return of(null);
          } else {
            throw err;
          }
        }),
        map(() => this.token),
        tap(() => {
          // the token may have been dropped meanwhile, when the server refused it
          this.tokenSubject.next(this.token);
        }),
      );
  }

  // Keeps the fresh token the server sent back on an authenticated call (X-Refreshed-Token), so the
  // next call extends the session. Unlike loadToken, it neither reloads the roles (that call would
  // come back here) nor signs out on a bad value: it only replaces a held token of the same account
  // by one that expires later, so a late or out-of-order answer is ignored.
  // The fresh token stays in memory only: local storage keeps what the sign-in wrote, so another tab
  // never writes back a session the user signed out of. A reload starts again from the stored token.
  renewToken(encodedToken: string | null | undefined): void {
    const heldToken = this.token;
    if (heldToken === null || !encodedToken) {
      return;
    }

    let decodedToken;
    try {
      decodedToken = this.jwtHelper.decodeToken(encodedToken);
    } catch (e) {
      console.warn('cannot decode refreshed jwtToken');
      return;
    }

    if (!decodedToken
      || typeof decodedToken.exp !== 'number'
      || decodedToken.sub !== heldToken.decodedToken.sub
      || !(decodedToken.exp > heldToken.decodedToken.exp)) {
      return;
    }

    const expirationDate = new Date(0);
    expirationDate.setUTCSeconds(decodedToken.exp);

    this.token = {
      encodedToken,
      decodedToken,
      expirationDate,
    };
  }

  private reloadPermissions(): Observable<any> {
    return this.userMeService.getUserMe()
      .pipe(
        tap((roles: string[]) => {
          this.permissionsService.loadPermissions(roles);
        }),
      );
  }

  public cleanStorage(): void {
    this.token = null;
    this.tokenSubject.next(null);
    this.storageService.remove(this.localStorageTokenKey);
    this.permissionsService.flushPermissions();
  }
}
