import { TestBed } from '@angular/core/testing';

import { ContentsApiService } from './contents-api.service';
import { APP_CONFIG } from "../../../app-config";
import { HttpClientTestingModule, HttpTestingController } from "@angular/common/http/testing";
import { IContent } from '../../content/interfaces/content';
import { HTTP_INTERCEPTORS, HttpHandler, HttpRequest } from "@angular/common/http";

describe('ContentsApiService', () => {
  let service: ContentsApiService;
  let httpMock: HttpTestingController;
  const url = 'http://back/content/login-announcement';
  const announcement: IContent = {
    id: 1, title: 'Login announcement', richText: '<p>Closed</p>', slug: 'login-announcement', enabled: true,
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [{
        provide: APP_CONFIG,
        useValue: { back_url: 'http://back/' }
      }, {
        // Stands in for the app's token and auth-error interceptors.
        provide: HTTP_INTERCEPTORS,
        useValue: {
          intercept: (req: HttpRequest<unknown>, next: HttpHandler) =>
            next.handle(req.clone({ setHeaders: { Authorization: 'Bearer t' } })),
        },
        multi: true,
      }],
      imports: [
        HttpClientTestingModule,
      ]
    });
    service = TestBed.inject(ContentsApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => httpMock.verify());

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  it('emits the login announcement when it is enabled', () => {
    let result: IContent | null | undefined;
    service.getLoginAnnouncement().subscribe((content) => result = content);
    httpMock.expectOne(url).flush(announcement);
    expect(result).toEqual(announcement);
  });

  it('reads the login announcement without going through the interceptors', () => {
    service.getLoginAnnouncement().subscribe();
    const req = httpMock.expectOne(url);
    expect(req.request.headers.has('Authorization')).toBeFalse();
    req.flush(announcement);
  });

  it('still sends other content requests through the interceptors', () => {
    service.getContentBySlug('welcome').subscribe();
    const req = httpMock.expectOne('http://back/content/welcome');
    expect(req.request.headers.get('Authorization')).toBe('Bearer t');
    req.flush(announcement);
  });

  it('emits null when the login announcement comes back disabled', () => {
    let result: IContent | null | undefined;
    service.getLoginAnnouncement().subscribe((content) => result = content);
    httpMock.expectOne(url).flush({ ...announcement, enabled: false });
    expect(result).toBeNull();
  });

  it('emits null, not an error, when the back answers 404 (disabled or absent)', () => {
    let result: IContent | null | undefined;
    let failed = false;
    service.getLoginAnnouncement().subscribe({ next: (content) => result = content, error: () => failed = true });
    httpMock.expectOne(url).flush(null, { status: 404, statusText: 'Not Found' });
    expect(result).toBeNull();
    expect(failed).toBeFalse();
  });

  it('emits null, not an error, when an older back answers 401 to a visitor not logged in', () => {
    let result: IContent | null | undefined;
    let failed = false;
    service.getLoginAnnouncement().subscribe({ next: (content) => result = content, error: () => failed = true });
    httpMock.expectOne(url).flush(null, { status: 401, statusText: 'Unauthorized' });
    expect(result).toBeNull();
    expect(failed).toBeFalse();
  });
});
