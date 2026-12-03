import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { ActivatedRouteSnapshot, Router, RouterStateSnapshot } from '@angular/router';
import { RouterTestingModule } from '@angular/router/testing';
import { NgxPermissionsModule } from 'ngx-permissions';
import { APP_CONFIG } from '../../../app-config';
import { AuthGuard } from './auth.guard';
import { LoginGuard } from './login.guard';
import { TokenService } from './token.service';
import {
  DAY_MS,
  jwtExpiringAt,
  restoreBrowserClock,
  setBrowserClock,
  STORED_TOKEN_KEY,
} from 'src/testing/session-test-helpers';

const BACK_URL = 'http://back.test/';

// A user whose session the server accepts reaches the app and never sees the login page, whatever
// the browser clock says.
describe('AuthGuard and LoginGuard with the browser clock off', () => {
  let authGuard: AuthGuard;
  let loginGuard: LoginGuard;
  let tokenService: TokenService;
  let backend: HttpTestingController;
  let navigate: jasmine.Spy;

  beforeEach(() => {
    localStorage.removeItem(STORED_TOKEN_KEY);
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule, NgxPermissionsModule.forRoot(), RouterTestingModule],
      providers: [
        AuthGuard,
        LoginGuard,
        {
          provide: APP_CONFIG,
          useValue: { back_url: BACK_URL, front_url: 'http://front.test', cas: { login_url: '', logout_url: '' } },
        },
      ],
    });
    authGuard = TestBed.inject(AuthGuard);
    loginGuard = TestBed.inject(LoginGuard);
    tokenService = TestBed.inject(TokenService);
    backend = TestBed.inject(HttpTestingController);
    navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
  });

  afterEach(() => {
    restoreBrowserClock();
    localStorage.removeItem(STORED_TOKEN_KEY);
  });

  function signIn(): void {
    tokenService.loadToken(jwtExpiringAt(Date.now() + DAY_MS)).subscribe();
    backend.expectOne(`${BACK_URL}user/roles/`).flush(['ROLE_USER']);
  }

  function enter(url: string): boolean {
    return authGuard.canActivate({} as ActivatedRouteSnapshot, { url } as RouterStateSnapshot);
  }

  it('AuthGuard lets a signed-in user into the app when the clock is 2 days ahead', () => {
    signIn();
    setBrowserClock(2 * DAY_MS);

    expect(enter('/shell')).toBeTrue();
    expect(navigate).not.toHaveBeenCalled();
  });

  it('AuthGuard lets a signed-in user into the app when the clock is 2 days behind', () => {
    signIn();
    setBrowserClock(-2 * DAY_MS);

    expect(enter('/shell')).toBeTrue();
    expect(navigate).not.toHaveBeenCalled();
  });

  it('AuthGuard sends a user without a token to the login page and remembers where they were going', () => {
    expect(enter('/shell?course_id=7')).toBeFalse();

    expect(navigate).toHaveBeenCalledWith(['login'], { queryParams: { redirectTo: '/shell?course_id=7' } });
  });

  it('LoginGuard sends a signed-in user to their courses when the clock is 2 days ahead', () => {
    signIn();
    setBrowserClock(2 * DAY_MS);

    expect(loginGuard.canActivate()).toBeFalse();
    expect(navigate).toHaveBeenCalledWith(['/shell']);
  });

  it('LoginGuard sends a signed-in user to their courses when the clock is 2 days behind', () => {
    signIn();
    setBrowserClock(-2 * DAY_MS);

    expect(loginGuard.canActivate()).toBeFalse();
    expect(navigate).toHaveBeenCalledWith(['/shell']);
  });

  it('LoginGuard shows the login page to a user without a token', () => {
    expect(loginGuard.canActivate()).toBeTrue();
    expect(navigate).not.toHaveBeenCalled();
  });
});
