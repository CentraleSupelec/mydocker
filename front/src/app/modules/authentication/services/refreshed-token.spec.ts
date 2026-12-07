import { TestBed } from '@angular/core/testing';
import { HTTP_INTERCEPTORS, HttpClient } from '@angular/common/http';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { NgxPermissionsModule } from 'ngx-permissions';
import { APP_CONFIG } from '../../../app-config';
import { AddTokenInterceptor } from './add-token.interceptor';
import { TokenService } from './token.service';

/**
 * The back answers every authenticated call with a fresh token in the response header
 * `X-Refreshed-Token`, valid for a full lifetime from that call. The page keeps the session alive by
 * storing it and sending it on its next call. These tests use the real `TokenService` and the real
 * `AddTokenInterceptor` on a fake back end.
 */
describe('Refreshed session token', () => {
  const BACK = 'http://back.test/';
  const HEADER = 'X-Refreshed-Token';
  const STORAGE_KEY = 'mydocker_token';
  const NOW = Math.floor(Date.now() / 1000);

  let http: HttpClient;
  let backend: HttpTestingController;
  let tokenService: TokenService;

  function base64Url(value: object): string {
    return btoa(JSON.stringify(value)).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_');
  }

  /** A token shaped like the back's: only the payload matters to the page. */
  function makeToken(subject: string, expiresAt: number): string {
    const payload = {
      iss: 'thuv', sub: subject, email: `${subject}@example.org`, origin: 'CAS', iat: expiresAt - 3600, exp: expiresAt,
    };
    return `${base64Url({ alg: 'HS256', typ: 'JWT' })}.${base64Url(payload)}.signature`;
  }

  const first = makeToken('alice', NOW + 60);
  const fresh = makeToken('alice', NOW + 3600);
  const freshest = makeToken('alice', NOW + 7200);

  function signIn(encodedToken: string): void {
    tokenService.loadToken(encodedToken).subscribe();
    backend.expectOne(`${BACK}user/roles/`).flush(['ROLE_USER']);
  }

  function callBack(): void {
    http.get(`${BACK}courses/active`).subscribe({ error: () => undefined });
  }

  beforeEach(() => {
    localStorage.removeItem(STORAGE_KEY);
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule, NgxPermissionsModule.forRoot()],
      providers: [
        { provide: APP_CONFIG, useValue: { back_url: BACK, front_url: 'http://front.test' } },
        { provide: HTTP_INTERCEPTORS, useClass: AddTokenInterceptor, multi: true },
      ],
    });
    http = TestBed.inject(HttpClient);
    backend = TestBed.inject(HttpTestingController);
    tokenService = TestBed.inject(TokenService);
  });

  afterEach(() => {
    localStorage.removeItem(STORAGE_KEY);
  });

  it('keeps the token the back sends back in memory, the stored copy stays the sign-in token', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()?.encodedToken).toBe(fresh);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
  });

  it('sends the fresh token on the next call to the back', () => {
    signIn(first);
    callBack();
    const firstCall = backend.expectOne(`${BACK}courses/active`);
    expect(firstCall.request.headers.get('Authorization')).toBe(`Bearer ${first}`);
    firstCall.flush([], { headers: { [HEADER]: fresh } });

    callBack();
    const secondCall = backend.expectOne(`${BACK}courses/active`);

    expect(secondCall.request.headers.get('Authorization')).toBe(`Bearer ${fresh}`);
    secondCall.flush([]);
  });

  it('follows the new expiry date and claims of the fresh token', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()?.decodedToken.exp).toBe(NOW + 3600);
    expect(tokenService.getToken()?.expirationDate.getTime()).toBe((NOW + 3600) * 1000);
    expect(tokenService.getToken()?.decodedToken.sub).toBe('alice');
  });

  it('does not ask for the roles again when it keeps a fresh token', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    backend.expectNone(`${BACK}user/roles/`);
  });

  it('keeps the fresh token carried by an error answer other than 401, the call still counted', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`)
      .flush('not found', { status: 404, statusText: 'Not Found', headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()?.encodedToken).toBe(fresh);
  });

  it('leaves the token alone when the answer carries no fresh token', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([]);

    expect(tokenService.getToken()?.encodedToken).toBe(first);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
  });

  it('does not bring a signed-out user back when a late answer carries a fresh token', () => {
    signIn(first);
    callBack();
    const inFlight = backend.expectOne(`${BACK}courses/active`);

    tokenService.cleanStorage();
    inFlight.flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()).toBeNull();
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('does not start a session from a fresh token when none is held', () => {
    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()).toBeNull();
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('ignores a fresh token that belongs to another account', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: makeToken('bob', NOW + 3600) } });

    expect(tokenService.getToken()?.encodedToken).toBe(first);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
  });

  it('never replaces a token by one that expires sooner (answers arriving out of order)', () => {
    signIn(freshest);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()?.encodedToken).toBe(freshest);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(freshest);
  });

  it('ignores a header that is not a token, and keeps the session', () => {
    signIn(first);

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: 'garbage' } });

    expect(tokenService.getToken()?.encodedToken).toBe(first);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
  });

  it('ignores the header on an answer from another host', () => {
    signIn(first);

    http.get('http://other.test/anything').subscribe();
    backend.expectOne('http://other.test/anything').flush([], { headers: { [HEADER]: fresh } });

    expect(tokenService.getToken()?.encodedToken).toBe(first);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
  });

  it('does not write the session back to storage after another tab signed out', () => {
    signIn(first);
    localStorage.removeItem(STORAGE_KEY); // the other tab's sign-out

    callBack();
    backend.expectOne(`${BACK}courses/active`).flush([], { headers: { [HEADER]: fresh } });

    expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
  });
});
