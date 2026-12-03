import { Inject, Injectable } from '@angular/core';
import { APP_CONFIG, IAppConfig } from "../../../app-config";
import { HttpBackend, HttpClient } from "@angular/common/http";
import { Observable, of } from "rxjs";
import { catchError, map } from "rxjs/operators";
import { IContent } from '../../content/interfaces/content';

// The one content block the back serves without login. Administrators enable it and write its
// text from the content admin page; the front shows it on the login page and the student list.
export const LOGIN_ANNOUNCEMENT_SLUG = 'login-announcement';

@Injectable({
  providedIn: 'root'
})
export class ContentsApiService {
  // Skips every interceptor: no token is sent, and a failure never reaches the auth error
  // handling, which would otherwise sign a visitor out from the login page itself.
  private readonly anonymousHttpClient: HttpClient;

  constructor(
    @Inject(APP_CONFIG) private readonly config: IAppConfig,
    private readonly httClient: HttpClient,
    httpBackend: HttpBackend,
  ) {
    this.anonymousHttpClient = new HttpClient(httpBackend);
  }

  getContentBySlug(slug: string): Observable<IContent> {
    return this.httClient.get<IContent>(`${this.config.back_url}content/${slug}`);
  }

  // Emits the announcement when it is enabled, null otherwise. Always read as a visitor not
  // logged in, the same request on the login page and on the student list. The back answers
  // 404 when the block is disabled or absent, and an older back answers 401: every failure
  // means "nothing to show", never an error on the page.
  getLoginAnnouncement(): Observable<IContent | null> {
    return this.anonymousHttpClient.get<IContent>(
      `${this.config.back_url}content/${LOGIN_ANNOUNCEMENT_SLUG}`
    ).pipe(
      map((content) => (content?.enabled ? content : null)),
      catchError(() => of(null)),
    );
  }
}
