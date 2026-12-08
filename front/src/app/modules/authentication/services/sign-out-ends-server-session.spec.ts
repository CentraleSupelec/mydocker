import { fakeAsync, TestBed, tick } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { Router } from '@angular/router';
import { RouterTestingModule } from '@angular/router/testing';
import { NgxPermissionsModule } from 'ngx-permissions';
import { OidcSecurityService } from 'angular-auth-oidc-client';
import { APP_CONFIG } from '../../../app-config';
import { AuthService } from './auth.service';
import { TokenService } from './token.service';
import { STORED_TOKEN_KEY } from 'src/testing/session-test-helpers';

const BACK_URL = 'http://back.test/';
// Shared value with the back half: POST auth/logout, bearer token, answered 204.
const LOGOUT_URL = `${BACK_URL}auth/logout`;
// The sign-out waits for the server at most this long.
const TIME_BOX_MS = 3000;
const HOUR_MS = 60 * 60 * 1000;

function base64Url(value: object): string {
  return btoa(JSON.stringify(value)).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_');
}

/** A JWT shaped like the back's for a magic-link guest. Not signed: the front never checks. */
function magicLinkToken(expiresAtMs: number): string {
  const payload = {
    sub: 'guest@example.org',
    email: 'guest@example.org',
    origin: 'MAGIC_LINK',
    iss: 'thuv',
    iat: Math.floor((expiresAtMs - HOUR_MS) / 1000),
    exp: Math.floor(expiresAtMs / 1000),
  };
  return `${base64Url({ alg: 'HS256', typ: 'JWT' })}.${base64Url(payload)}.signature`;
}

// Signing out ends the session on the server too: the front tells the back, with the token the tab
// holds, before it drops the session and leaves the page. A failed or slow call never keeps the
// user signed in.
describe('Sign-out on the server', () => {
  let auth: AuthService;
  let tokenService: TokenService;
  let backend: HttpTestingController;
  let navigate: jasmine.Spy;

  beforeEach(() => {
    localStorage.removeItem(STORED_TOKEN_KEY);
    TestBed.configureTestingModule({
      imports: [RouterTestingModule.withRoutes([]), NgxPermissionsModule.forRoot(), HttpClientTestingModule],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: {
            back_url: BACK_URL,
            front_url: 'http://front.test',
            cas: { login_url: 'http://cas.test/login', logout_url: 'http://cas.test/logout' },
          },
        },
        {
          provide: OidcSecurityService,
          useValue: jasmine.createSpyObj('OidcSecurityService', ['isAuthenticated', 'logoffLocal', 'logoffAndRevokeTokens']),
        },
      ],
    });
    auth = TestBed.inject(AuthService);
    tokenService = TestBed.inject(TokenService);
    backend = TestBed.inject(HttpTestingController);
    navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
  });

  afterEach(() => {
    backend.verify();
    localStorage.removeItem(STORED_TOKEN_KEY);
  });

  /** Signs a magic-link guest in, then lets the tab renew its token in memory, as calls do. */
  function signedInWithRenewedToken(): string {
    const signIn = magicLinkToken(Date.now() + HOUR_MS);
    tokenService.loadToken(signIn).subscribe();
    backend.expectOne(`${BACK_URL}user/roles/`).flush(['ROLE_USER']);
    const renewed = magicLinkToken(Date.now() + 2 * HOUR_MS);
    tokenService.renewToken(renewed);
    expect(tokenService.getToken()?.encodedToken).withContext('precondition: renewed in memory').toBe(renewed);
    return renewed;
  }

  function expectSignedOut(): void {
    expect(tokenService.isSignedIn()).withContext('session held in memory').toBeFalse();
    expect(localStorage.getItem(STORED_TOKEN_KEY)).withContext('stored sign-in token').toBeNull();
    expect(navigate).toHaveBeenCalledWith(['/login']);
  }

  it('posts auth/logout with the token the tab holds, then signs out', fakeAsync(() => {
    const held = signedInWithRenewedToken();

    auth.signOut();
    const call = backend.expectOne(LOGOUT_URL);
    expect(call.request.method).toBe('POST');
    expect(call.request.headers.get('Authorization')).toBe(`Bearer ${held}`);
    call.flush(null, { status: 204, statusText: 'No Content' });
    tick();

    expectSignedOut();
  }));

  it('leaves the page only once the server has answered', fakeAsync(() => {
    signedInWithRenewedToken();

    auth.signOut();
    const call = backend.expectOne(LOGOUT_URL);
    tick();
    // Leaving the page (CAS logout, login page) before the answer would cancel the call.
    expect(navigate).not.toHaveBeenCalled();

    call.flush(null, { status: 204, statusText: 'No Content' });
    tick();
    expectSignedOut();
  }));

  it('still signs out when the server call fails', fakeAsync(() => {
    signedInWithRenewedToken();

    auth.signOut();
    backend.expectOne(LOGOUT_URL).flush('down', { status: 503, statusText: 'Service Unavailable' });
    tick();

    expectSignedOut();
  }));

  it('still signs out when the server does not answer in time', fakeAsync(() => {
    signedInWithRenewedToken();

    auth.signOut();
    const call = backend.expectOne(LOGOUT_URL);
    tick(TIME_BOX_MS);

    expectSignedOut();
    expect(call.cancelled).withContext('the late call is dropped').toBeTrue();
  }));
});
