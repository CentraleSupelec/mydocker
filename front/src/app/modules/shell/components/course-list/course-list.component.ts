import { AfterViewInit, Component, Inject, OnDestroy, OnInit } from "@angular/core";
import { ActivatedRoute, ParamMap, Router } from "@angular/router";
import { ISession } from "../../interfaces/session";
import { IBasicCourseWithSession } from "../../interfaces/course";
import { FormControl } from "@angular/forms";
import { catchError, filter, map, mergeMap, startWith, switchMap, take, takeUntil, tap } from "rxjs/operators";
import { APP_CONFIG, IAppConfig } from "src/app/app-config";
import { UserCourseApiService } from "../../services/user-course-api.service";
import { interval, of, Subject } from "rxjs";
import { ContentsApiService } from "src/app/modules/content-access/services/contents-api.service";
import { IContent } from "src/app/modules/content/interfaces/content";
import { TranslateService } from "@ngx-translate/core";
import { excludePlanifiedFromPast } from "./exclude-planified-from-past";
import { launchIntentFor } from "./launch-intent";
import { LaunchIntent } from "../../interfaces/launch-intent";


@Component({
  selector: 'app-course-list',
  templateUrl: './course-list.component.html',
  styleUrls: ['./course-list.component.css']
})
export class CourseListComponent implements OnInit, OnDestroy, AfterViewInit {
  selectSessionId: number | null = null;
  planified: IBasicCourseWithSession[] = [];
  past: IBasicCourseWithSession[] = [];
  launchSessionId: number | undefined = undefined;
  courseId: number | undefined = undefined;
  userRedirect: string | undefined = undefined;
  documentationUrl: string | undefined = undefined;
  showInformationMessage: boolean = false;
  errorMessage: string | null = null;
  loadFailed = false;
  activeCourses: Record<string, boolean> = {};
  private destroy$ = new Subject<void>();
  welcomeContent: IContent | null = null;
  loginAnnouncement: IContent | null = null;

  constructor(
    @Inject(APP_CONFIG) readonly config: IAppConfig,
    private readonly route: ActivatedRoute,
    private readonly router: Router,
    private readonly userCourseApiService: UserCourseApiService,
    private readonly contentsApiService: ContentsApiService,
    private readonly translate: TranslateService
  ) {}

  ngOnInit(): void {
    const helpInfo = this.config.information?.find((info) => info.name === "help");
    this.documentationUrl = helpInfo?.url || "https://example.com/documentation";
    this.showInformationMessage = !!helpInfo;

    this.contentsApiService.getLoginAnnouncement().subscribe((content) => {
      this.loginAnnouncement = content;
    });

    this.contentsApiService.getContentBySlug("welcome").subscribe({
      next: (content) => {
        this.welcomeContent = content;
      },
      error: (err) => {
        // No welcome text written yet answers 404: nothing to show and nothing to log.
        if (err?.status !== 404) {
          console.error('Failed to load welcome content', err);
        }
      }
    });

    this.route.data
    .pipe(
      mergeMap((routeData) => {
        // The resolvers emit null when their call failed; undefined just means no data.
        this.loadFailed = routeData.courses === null || routeData.sessions === null;
        routeData.courses?.forEach((course: IBasicCourseWithSession) => {
          this.activeCourses[course.id.toString()] = false;
        });

        // A failed load leaves no courses; keep the lists empty so a course_id redirect still runs.
        this.planified = (routeData.courses ?? []).map(((course: IBasicCourseWithSession) => {
            const startOfToday = new Date();
            startOfToday.setHours(0, 0, 0, 0);

            return {
              ...course,
              sessions: course.sessions.filter(session => session.startDateTime >= startOfToday.valueOf())
            };
          }))
          .filter((course: IBasicCourseWithSession) => course.sessions?.length > 0)
          .sort((a: IBasicCourseWithSession, b: IBasicCourseWithSession) =>
            a.sessions.sort((a: ISession, b: ISession) => a.startDateTime - b.startDateTime)[0].startDateTime
            - b.sessions.sort((a: ISession, b: ISession) => a.startDateTime - b.startDateTime)[0].startDateTime
          )
        ;
        const past = (routeData.courses ?? []).map(((course: IBasicCourseWithSession) => {
            const startOfToday = new Date()
            startOfToday.setHours(0, 0, 0, 0);
            return {
              ...course,
              sessions: course.sessions.filter(session =>
                session.startDateTime < startOfToday.valueOf()
              )
            };
          }))
          .filter((course: IBasicCourseWithSession) => course.sessions?.length > 0)
          .sort((a: IBasicCourseWithSession, b: IBasicCourseWithSession) =>
            (b.lastStartDate ? new Date(b.lastStartDate).getTime() : (b.createdAt ? new Date(b.createdAt).getTime() : 0))
            - (a.lastStartDate ? new Date(a.lastStartDate).getTime() : (a.createdAt ? new Date(a.createdAt).getTime() : 0)));
        this.past = excludePlanifiedFromPast(this.planified, past);
        return this.route.queryParamMap;
      }),
      take(1),
      map((queryParamMap) => {
        if (queryParamMap.has("course_id")) {
          this.courseId = parseInt(<string>queryParamMap.get("course_id"));
          let sessionId = this.planified.find((course) => course.id === this.courseId)?.sessions[0].id;
          if (undefined === sessionId) {
            sessionId = this.past.find((course) => course.id === this.courseId)?.sessions[0].id;
          }
          if (sessionId) {
            this.selectSessionId = sessionId;
            this.userCourseApiService.getIsGpu(this.courseId).pipe(
              filter(isGpu => !isGpu),
              tap(() => this.launchSessionId = sessionId)
            ).subscribe();
          }
          this.stripConsumedCourseId(queryParamMap);
        }
        this.userRedirect = queryParamMap.get("user_redirect") ?? undefined;
      })
    ).subscribe();
    this.route.queryParamMap.subscribe(
      queryParamMap => {
        if(queryParamMap.has('session_id')) {
          this.selectSessionId = parseInt(<string>queryParamMap.get('session_id'));
        }

        if(queryParamMap.has('error_message')) {
          this.errorMessage = queryParamMap.get('error_message');

          this.router.navigate([], {
            queryParams: this.paramsWithout(queryParamMap, 'error_message'),
            replaceUrl: true
          });
        }
      }
    )

    interval(this.config.polling_interval_in_milliseconds).pipe(
      startWith(0),
      switchMap(() =>
        this.userCourseApiService.getUserActiveCourses().pipe(
          catchError(_ => {
            return of(null);
          })
        )
      ),
      takeUntil(this.destroy$)
    ).subscribe(courses => {
      if (!courses) return;

      const newActiveCourses: Record<string, boolean> = {};

      Object.keys(this.activeCourses).forEach(id => {
        newActiveCourses[id] = false;
      });

      courses.forEach((courseId: string | number) => {
        const key = courseId.toString();
        if (newActiveCourses.hasOwnProperty(key)) {
          newActiveCourses[key] = true;
        }
      });

      this.activeCourses = newActiveCourses;
    });
  }

  dismiss() {
    this.errorMessage = null;
  }

  /**
   * The launch parameter is an instruction, and it has now been carried out. Left in the URL, a
   * reload would carry it out again. `user_redirect` stays: on its own it starts nothing, and it
   * also decides which connection button may be clicked for the student.
   */
  private stripConsumedCourseId(queryParamMap: ParamMap): void {
    this.router.navigate([], {
      queryParams: this.paramsWithout(queryParamMap, 'course_id'),
      replaceUrl: true
    });
  }

  private paramsWithout(queryParamMap: ParamMap, consumed: string): { [key: string]: string | null } {
    const params: { [key: string]: string | null } = queryParamMap.keys.reduce(
      (acc, key) => ({ ...acc, [key]: queryParamMap.get(key) }), {}
    );
    delete params[consumed];

    return params;
  }

  ngAfterViewInit() {
    if (!this.selectSessionId) {
      return;
    }
    // mandatory to compute the right offset only when all accordions are initialized (and closed)
    setTimeout(() => {
      document.getElementById(this.getSessionHtmlId(
        this.selectSessionId
      ))?.scrollIntoView();
    }, 0);
  }

  afterExpand(element: ISession) {
    this.selectSessionId = element.id;
    this.router.navigate([], {
      relativeTo: this.route,
      queryParams: {
        session_id: element.id,
        course_id: null,
      },
      queryParamsHandling: "merge"
    });
  }

  afterCollapse(element: ISession) {
    if (this.selectSessionId === element.id) {
      this.router.navigate([], {
        relativeTo: this.route,
        queryParams: {
          session_id: null,
          course_id: null,
        },
        queryParamsHandling: "merge"
      });
      this.selectSessionId = null;
    }
  }

  getSessionHtmlId(sessionId: number | null): string {
    return `session-${sessionId}`;
  }

  getDaysUntil(date: number | string): string {
    if (date === null) {
      return '';
    }

    const startDate = new Date(date);
    const now = new Date();

    const diffTimeInDays =
      (startDate.getTime() - now.getTime()) / (1000 * 60 * 60 * 24);

    const absDiffTimeInDays = Math.abs(diffTimeInDays);
    const isFuture = diffTimeInDays >= 0;

    const keyBase = isFuture ? 'date.future' : 'date.past';

    if (absDiffTimeInDays < 1) {
      return this.translate.instant(`container.${keyBase}.lessThanDay`);
    }

    const count = Math.floor(absDiffTimeInDays);

    return this.translate.instant(`container.${keyBase}.days`, { count });
  }

  ngOnDestroy(): void {
    this.destroy$.next();
    this.destroy$.complete();
  }

  isExpanded(element: IBasicCourseWithSession): boolean {
    return (
      element.sessions[0].id === this.selectSessionId ||
      this.isActive(element)
    );
  }

  intentFor(element: IBasicCourseWithSession): LaunchIntent {
    return launchIntentFor(element, this.launchSessionId);
  }

  isActive(element: IBasicCourseWithSession): boolean {
    return !!this.activeCourses[element.id.toString()];
  }
}
