import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { NgxPermissionsModule } from 'ngx-permissions';
import { APP_CONFIG } from '../../../app-config';
import { TokenService } from './token.service';
import {
  DAY_MS,
  jwtExpiringAt,
  restoreBrowserClock,
  setBrowserClock,
  STORED_TOKEN_KEY,
} from 'src/testing/session-test-helpers';

const BACK_URL = 'http://back.test/';

// Only the server judges a session. The browser clock plays no part in whether the user counts as
// signed in, so a clock that is days off must change nothing.
describe('TokenService session and the browser clock', () => {
  let service: TokenService;
  let backend: HttpTestingController;

  beforeEach(() => {
    localStorage.removeItem(STORED_TOKEN_KEY);
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule, NgxPermissionsModule.forRoot()],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: { back_url: BACK_URL, front_url: 'http://front.test', cas: { login_url: '', logout_url: '' } },
        },
      ],
    });
    service = TestBed.inject(TokenService);
    backend = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    restoreBrowserClock();
    localStorage.removeItem(STORED_TOKEN_KEY);
  });

  function loadToken(encodedToken: string): void {
    service.loadToken(encodedToken).subscribe();
    backend.expectOne(`${BACK_URL}user/roles/`).flush(['ROLE_USER']);
  }

  it('is not signed in before any token is loaded', () => {
    expect(service.isSignedIn()).toBeFalse();
  });

  it('is signed in with a token the server just issued', () => {
    loadToken(jwtExpiringAt(Date.now() + DAY_MS));

    expect(service.isSignedIn()).toBeTrue();
  });

  it('is signed in when the browser clock is 2 days ahead', () => {
    loadToken(jwtExpiringAt(Date.now() + DAY_MS));
    setBrowserClock(2 * DAY_MS);

    expect(service.isSignedIn()).toBeTrue();
  });

  it('is signed in when the browser clock is 2 days behind', () => {
    loadToken(jwtExpiringAt(Date.now() + DAY_MS));
    setBrowserClock(-2 * DAY_MS);

    expect(service.isSignedIn()).toBeTrue();
  });

  it('does not compare the token expiry date with the browser clock', () => {
    loadToken(jwtExpiringAt(Date.now() - 60 * 60 * 1000));

    expect(service.isSignedIn()).toBeTrue();
  });

  it('restores the stored token at startup when the browser clock is 2 days ahead', () => {
    localStorage.setItem(STORED_TOKEN_KEY, jwtExpiringAt(Date.now() + DAY_MS));
    setBrowserClock(2 * DAY_MS);

    service.signInFromStorage().subscribe();
    backend.expectOne(`${BACK_URL}user/roles/`).flush(['ROLE_USER']);

    expect(service.getToken()).not.toBeNull();
    expect(service.isSignedIn()).toBeTrue();
  });

  it('is signed out again once the token is cleaned', () => {
    loadToken(jwtExpiringAt(Date.now() + DAY_MS));

    service.cleanStorage();

    expect(service.isSignedIn()).toBeFalse();
    expect(localStorage.getItem(STORED_TOKEN_KEY)).toBeNull();
  });
});
