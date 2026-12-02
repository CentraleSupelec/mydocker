import { ComponentFixture, TestBed } from '@angular/core/testing';

import { SignInComponent } from './sign-in.component';
import { APP_CONFIG } from "../../../../app-config";
import { ActivatedRoute, convertToParamMap } from "@angular/router";
import { of } from "rxjs";
import { MatProgressSpinnerModule } from "@angular/material/progress-spinner";
import { NavigationService } from "../../../utils/services/navigation.service";
import { AuthModule } from "angular-auth-oidc-client";
import { RouterTestingModule } from "@angular/router/testing";
import { MatTooltipModule } from "@angular/material/tooltip";
import { MatMenuModule } from "@angular/material/menu";
import { NgxPermissionsModule } from "ngx-permissions";
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { Location } from "@angular/common";
import { ContentsApiService } from "src/app/modules/content-access/services/contents-api.service";

describe('SignInComponent', () => {
  let component: SignInComponent;
  let fixture: ComponentFixture<SignInComponent>;
  let contentsApi: jasmine.SpyObj<ContentsApiService>;

  beforeEach(async () => {
    contentsApi = jasmine.createSpyObj('ContentsApiService', ['getLoginAnnouncement']);
    contentsApi.getLoginAnnouncement.and.returnValue(of(null));
    const queryParamMap = of(convertToParamMap({}))
    await TestBed.configureTestingModule({
      declarations: [ SignInComponent ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: {
            back_url: '',
            front_url: '',
            cas: {
              login_url: '',
              logout_url: '',
            },
          },
        },
        {
          provide: ActivatedRoute,
          useValue: {
            queryParamMap: queryParamMap,
            snapshot: {
              data: {},
              paramMap: convertToParamMap({})
            }
          }
        },
        {
          provide: NavigationService,
          useValue: jasmine.createSpyObj('NavigationService', ['navigateTo']),
        },
        { provide: ContentsApiService, useValue: contentsApi },
      ],
      imports: [
        TranslateTestingModule,
        MatProgressSpinnerModule,
        RouterTestingModule,
        MatTooltipModule,
        MatMenuModule,
        AuthModule.forRoot({}),
        NgxPermissionsModule.forRoot()
      ]
    })
    .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(SignInComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should show the error message from the router state in the alert banner', () => {
    spyOn(TestBed.inject(Location), 'getState').and.returnValue({ error_message: 'x' });
    component.config.cas.login_url = 'http://cas/login';

    component.ngOnInit();
    fixture.detectChanges();

    const banner: HTMLElement | null = fixture.nativeElement.querySelector('.alert-banner');
    expect(banner?.textContent).toContain('x');
  });

  it('shows the login announcement above the sign-in buttons when the back serves it', () => {
    contentsApi.getLoginAnnouncement.and.returnValue(of({
      id: 1, title: 'Login announcement', richText: '<p>Closed from 20 to 5</p>', slug: 'login-announcement', enabled: true,
    }));
    component.config.cas.login_url = 'http://cas/login';

    component.ngOnInit();
    fixture.detectChanges();

    const box: HTMLElement | null = fixture.nativeElement.querySelector('.login-announcement');
    expect(box?.textContent).toContain('Closed from 20 to 5');
    expect(fixture.nativeElement.querySelector('.card.has-announcement')).not.toBeNull();
  });

  it('shows no announcement box when there is nothing to show', () => {
    component.config.cas.login_url = 'http://cas/login';

    component.ngOnInit();
    fixture.detectChanges();

    expect(fixture.nativeElement.querySelector('.card')).not.toBeNull();
    expect(fixture.nativeElement.querySelector('.login-announcement')).toBeNull();
    expect(fixture.nativeElement.querySelector('.card.has-announcement')).toBeNull();
  });
});
