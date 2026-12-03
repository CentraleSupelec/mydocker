import { Location } from '@angular/common';
import { Component, NgZone } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { HttpClient } from '@angular/common/http';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { NavigationEnd, Router, Routes } from '@angular/router';
import { RouterTestingModule } from '@angular/router/testing';
import { NgxPermissionsModule } from 'ngx-permissions';
import { config } from 'rxjs';
import { filter } from 'rxjs/operators';
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { APP_CONFIG } from '../../../app-config';
import { AuthenticationModule } from '../authentication.module';
import { SignInComponent } from '../components/sign-in/sign-in.component';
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

@Component({ template: '<router-outlet></router-outlet>' })
class HostComponent {}

@Component({ template: '' })
class BlankComponent {}

const routes: Routes = [
  { path: 'login', component: BlankComponent, canActivate: [LoginGuard] },
  { path: 'shell', component: BlankComponent, canActivate: [AuthGuard] },
  { path: 'course/:courseUuid/magic-link', component: SignInComponent, data: { isMagicLink: true } },
];

// The real AuthenticationModule providers (guards, interceptors), the real routes of the login page
// and of the course access link, and a fake back end. What the server answers decides the session.
describe('A session the server refuses', () => {
  let fixture: ComponentFixture<HostComponent>;
  let zone: NgZone;
  let router: Router;
  let tokenService: TokenService;
  let http: HttpClient;
  let backend: HttpTestingController;
  let urls: string[];

  beforeEach(async () => {
    localStorage.removeItem(STORED_TOKEN_KEY);
    await TestBed.configureTestingModule({
      declarations: [HostComponent, BlankComponent],
      imports: [
        RouterTestingModule.withRoutes(routes),
        NgxPermissionsModule.forRoot(),
        TranslateTestingModule,
        NoopAnimationsModule,
        AuthenticationModule,
        // After AuthenticationModule, which imports HttpClientModule: the fake back end must win.
        HttpClientTestingModule,
      ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: {
            back_url: BACK_URL,
            front_url: 'http://front.test',
            cas: { login_url: 'http://cas.test/login', logout_url: 'http://cas.test/logout' },
          },
        },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(HostComponent);
    zone = TestBed.inject(NgZone);
    router = TestBed.inject(Router);
    tokenService = TestBed.inject(TokenService);
    http = TestBed.inject(HttpClient);
    backend = TestBed.inject(HttpTestingController);
    urls = [];
    router.events
      .pipe(filter((event): event is NavigationEnd => event instanceof NavigationEnd))
      .subscribe(event => urls.push(event.urlAfterRedirects));
    fixture.detectChanges();
  });

  afterEach(() => {
    restoreBrowserClock();
    localStorage.removeItem(STORED_TOKEN_KEY);
  });

  function answer(url: string, body: string | number | boolean | object | null, status = 200): void {
    zone.run(() => backend.expectOne(url).flush(body, { status, statusText: status === 200 ? 'OK' : 'Refused' }));
  }

  async function navigate(url: string): Promise<void> {
    await zone.run(() => router.navigateByUrl(url));
    fixture.detectChanges();
  }

  /** The user holds a token the server accepts: it answers 200 to the roles call that follows the load. */
  function signIn(): void {
    zone.run(() => tokenService.loadToken(jwtExpiringAt(Date.now() + DAY_MS)).subscribe());
    answer(`${BACK_URL}user/roles/`, ['ROLE_USER']);
  }

  /** What the app does at startup with a stored token the server no longer accepts. */
  async function startWithRefusedStoredToken(): Promise<void> {
    localStorage.setItem(STORED_TOKEN_KEY, jwtExpiringAt(Date.now() - DAY_MS));
    zone.run(() => tokenService.signInFromStorage().subscribe());
    answer(`${BACK_URL}user/roles/`, '', 401);
    await fixture.whenStable();
  }

  it('signs the user out and sends them to the login page, once, remembering the page, on a 401 from the server', async () => {
    signIn();
    await navigate('/shell?course_id=7');
    urls.length = 0;

    let refused: number | undefined;
    http.get(`${BACK_URL}courses/joined`).subscribe({ error: error => (refused = error.status) });
    answer(`${BACK_URL}courses/joined`, '', 401);
    await fixture.whenStable();

    expect(refused).toBe(401);
    expect(tokenService.getToken()).toBeNull();
    expect(localStorage.getItem(STORED_TOKEN_KEY)).toBeNull();
    expect(urls.length).toBe(1);
    const target = router.parseUrl(router.url);
    expect(target.root.children['primary'].segments.map(segment => segment.path)).toEqual(['login']);
    expect(target.queryParams['redirectTo']).toBe('/shell?course_id=7');
  });

  // An LTI launch lands on a page whose URL carries the launch token. Sending the user back there
  // with it would make AutologinGuard load the refused token again over the new session.
  it('leaves the LTI launch token out of the page it remembers', async () => {
    signIn();
    await navigate('/shell?course_id=7&idtoken=launch');
    urls.length = 0;

    http.get(`${BACK_URL}courses/joined`).subscribe({ error: () => undefined });
    answer(`${BACK_URL}courses/joined`, '', 401);
    await fixture.whenStable();

    const target = router.parseUrl(router.url);
    expect(target.root.children['primary'].segments.map(segment => segment.path)).toEqual(['login']);
    expect(target.queryParams['redirectTo']).toBe('/shell?course_id=7');
  });

  it('acts once when several requests of the same session are refused together', async () => {
    signIn();
    await navigate('/shell');
    urls.length = 0;

    http.get(`${BACK_URL}courses/joined`).subscribe({ error: () => undefined });
    http.get(`${BACK_URL}courses/active`).subscribe({ error: () => undefined });
    answer(`${BACK_URL}courses/joined`, '', 401);
    answer(`${BACK_URL}courses/active`, '', 401);
    await fixture.whenStable();

    expect(tokenService.getToken()).toBeNull();
    expect(urls.length).toBe(1);
  });

  // Polling keeps running for a moment after a sign-out that leaves for the CAS or OIDC logout page.
  // Its next request carries no token and gets a 401: sending the user to the login page then would
  // start an automatic sign-in that can replace the logout.
  it('does nothing on a 401 to a request sent with no token', async () => {
    await navigate('/shell');
    expect(tokenService.getToken()).toBeNull();
    urls.length = 0;

    http.get(`${BACK_URL}courses/active`).subscribe({ error: () => undefined });
    answer(`${BACK_URL}courses/active`, '', 401);
    await fixture.whenStable();

    expect(urls).toEqual([]);
  });

  it('keeps a newer session when a request sent with the previous token is refused late', async () => {
    signIn();
    await navigate('/shell');
    http.get(`${BACK_URL}courses/active`).subscribe({ error: () => undefined });
    const late = backend.expectOne(`${BACK_URL}courses/active`);

    // signed in again before the old request is answered
    zone.run(() => tokenService.loadToken(jwtExpiringAt(Date.now() + 2 * DAY_MS)).subscribe());
    answer(`${BACK_URL}user/roles/`, ['ROLE_USER']);
    const newer = tokenService.getToken();
    expect(late.request.headers.get('Authorization')).not.toBe('Bearer ' + newer?.encodedToken);
    urls.length = 0;

    zone.run(() => late.flush('', { status: 401, statusText: 'Refused' }));
    await fixture.whenStable();

    expect(tokenService.getToken()).toBe(newer);
    expect(localStorage.getItem(STORED_TOKEN_KEY)).toBe(newer?.encodedToken ?? null);
    expect(urls).toEqual([]);
  });

  it('signs the user out at startup when the server refuses the stored token', async () => {
    await startWithRefusedStoredToken();

    expect(tokenService.getToken()).toBeNull();
    expect(localStorage.getItem(STORED_TOKEN_KEY)).toBeNull();
  });

  it('does not sign the user out on a 401 from the sign-in calls', async () => {
    signIn();
    http.post(`${BACK_URL}auth/magic-link/login`, { token: 'x' }).subscribe({ error: () => undefined });
    answer(`${BACK_URL}auth/magic-link/login`, '', 401);
    await fixture.whenStable();

    expect(tokenService.getToken()).not.toBeNull();
    expect(urls).toEqual([]);
  });

  it('does not sign the user out on a 401 from another host', async () => {
    signIn();
    http.get('http://other.test/resource').subscribe({ error: () => undefined });
    answer('http://other.test/resource', '', 401);
    await fixture.whenStable();

    expect(tokenService.getToken()).not.toBeNull();
    expect(urls).toEqual([]);
  });

  it('does not sign the user out on a 403 from the server', async () => {
    signIn();
    http.get(`${BACK_URL}admin/courses/`).subscribe({ error: () => undefined });
    answer(`${BACK_URL}admin/courses/`, '', 403);
    await fixture.whenStable();

    expect(tokenService.getToken()).not.toBeNull();
    expect(urls).toEqual([]);
  });

  // The app boots in this order: the startup initializer (stored token, roles call) runs and
  // finishes first, then the router's initial navigation goes to the address bar's URL. A sign-out
  // that navigates during startup would take the place of that initial navigation and the user
  // would lose the page they came for.
  describe('at startup, before the first navigation', () => {
    async function bootAt(url: string): Promise<void> {
      TestBed.inject(Location).go(url);
      await startWithRefusedStoredToken();
      await zone.run(() => router.initialNavigation());
      await fixture.whenStable();
      fixture.detectChanges();
    }

    it('lands on the login page, remembering the page the user came for', async () => {
      await bootAt('/shell?course_id=7');

      const target = router.parseUrl(router.url);
      expect(target.root.children['primary'].segments.map(segment => segment.path)).toEqual(['login']);
      expect(target.queryParams['redirectTo']).toBe('/shell?course_id=7');
    });

    it('lands on the course access page when the link was opened with a session the server refuses', async () => {
      await bootAt('/course/abc/magic-link');
      expect(router.url).toBe('/course/abc/magic-link');
      expect(urls).toEqual(['/course/abc/magic-link']);

      answer(`${BACK_URL}courses/abc/externalAccess`, true);
      await fixture.whenStable();
      fixture.detectChanges();

      backend.expectNone(`${BACK_URL}courses/joined`);
      expect(fixture.nativeElement.querySelector('.magic-link-form')).not.toBeNull();
    });

    // The startup check fails for a reason that says nothing about the session (here a 503), so the
    // stored token stays. The server refuses it later, on the course list the link asks for. The
    // user must still reach the course: either the course access page stays, or the login page
    // remembers it in redirectTo. The token is not past its exp, so the course list is asked with
    // or without the browser-side expiry check, and the test requires that 401 to happen.
    it('keeps the course target when the server refuses the session after a failed startup check', async () => {
      localStorage.setItem(STORED_TOKEN_KEY, jwtExpiringAt(Date.now() + DAY_MS));
      TestBed.inject(Location).go('/course/abc/magic-link');
      zone.run(() => tokenService.signInFromStorage().subscribe());
      answer(`${BACK_URL}user/roles/`, '', 503);
      await fixture.whenStable();
      expect(tokenService.getToken()).withContext('a failed startup check keeps the session').not.toBeNull();

      await zone.run(() => router.initialNavigation());
      await fixture.whenStable();
      fixture.detectChanges();
      backend
        .match(`${BACK_URL}courses/abc/externalAccess`)
        .forEach(request => zone.run(() => request.flush(true)));
      await fixture.whenStable();
      // The course list must be asked: without it no 401 happens and the test proves nothing.
      // That call may have no error handler; rxjs 6 then rethrows the 401 from a timer and the
      // browser run stops. Thrown synchronously instead, it is caught here. The outcome below is
      // what counts.
      const courseList = backend.expectOne(`${BACK_URL}courses/joined`);
      config.useDeprecatedSynchronousErrorHandling = true;
      try {
        zone.run(() => courseList.flush('', { status: 401, statusText: 'Refused' }));
      } catch {
        // unhandled 401 of the course list call
      } finally {
        config.useDeprecatedSynchronousErrorHandling = false;
      }
      await fixture.whenStable();
      fixture.detectChanges();

      const target = router.parseUrl(router.url);
      const path = target.root.children['primary'].segments.map(segment => segment.path).join('/');
      const courseKept =
        path === 'course/abc/magic-link' ||
        (path === 'login' && target.queryParams['redirectTo'] === '/course/abc/magic-link');
      expect(courseKept).withContext(`ended on ${router.url}`).toBeTrue();
    });
  });

  describe('on the course access link', () => {
    it('shows the course access form for that course, and asks for no course list, once the stored session was refused', async () => {
      await startWithRefusedStoredToken();

      await navigate('/course/abc/magic-link');
      answer(`${BACK_URL}courses/abc/externalAccess`, true);
      await fixture.whenStable();
      fixture.detectChanges();

      backend.expectNone(`${BACK_URL}courses/joined`);
      expect(router.url).toBe('/course/abc/magic-link');
      expect(fixture.nativeElement.querySelector('.magic-link-form')).not.toBeNull();

      const signInComponent: SignInComponent = fixture.debugElement.query(By.directive(SignInComponent)).componentInstance;
      signInComponent.email = 'student@example.org';
      signInComponent.sendMagicLink();
      const request = backend.expectOne(`${BACK_URL}auth/magic-link`);
      expect(request.request.body).toEqual({ email: 'student@example.org', courseUuid: 'abc' });
    });

    it('takes a user whose session the server accepts to that course when the clock is 2 days ahead', async () => {
      signIn();
      setBrowserClock(2 * DAY_MS);

      await navigate('/course/abc/magic-link');
      answer(`${BACK_URL}courses/abc/externalAccess`, true);
      answer(`${BACK_URL}courses/joined`, [{ id: 7, uuid: 'abc' }]);
      await fixture.whenStable();

      expect(router.url).toBe('/shell?course_id=7');
    });
  });
});
