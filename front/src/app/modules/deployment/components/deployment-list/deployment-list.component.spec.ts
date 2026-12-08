import { ComponentFixture, TestBed } from '@angular/core/testing';

import { DeploymentListComponent } from './deployment-list.component';
import { DeploymentModule } from "../../deployment.module";
import { HttpClientTestingModule } from "@angular/common/http/testing";
import { RouterTestingModule } from "@angular/router/testing";
import { APP_CONFIG } from "../../../../app-config";
import { ActivatedRoute } from "@angular/router";
import { of } from "rxjs";
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { NoopAnimationsModule } from "@angular/platform-browser/animations";
import { By } from "@angular/platform-browser";
import { MatPaginator } from "@angular/material/paginator";
import { DeploymentApiService } from "../../services/deployment-api.service";
import { ConfirmDialogService } from "../../../utils/confirm-dialog/confirm-dialog.service";
import { TranslateService } from "@ngx-translate/core";

describe('DeploymentListComponent', () => {
  let component: DeploymentListComponent;
  let fixture: ComponentFixture<DeploymentListComponent>;
  let api: jasmine.SpyObj<DeploymentApiService>;

  const deployment = (id: number, type: 'launch' | 'clean') => ({
    id,
    type,
    updatedOn: 0,
    startDateTime: new Date(2026, 9, 20, 8, 0).getTime(),
    description: `recette-${id}`,
    cluster: 1,
    workers: [],
    sessions: [],
  });
  const page = { content: [deployment(2, 'launch'), deployment(1, 'clean')], totalElements: 60 };

  beforeEach(async () => {
    api = jasmine.createSpyObj<DeploymentApiService>('DeploymentApiService', ['getDeployments', 'deleteDeployment']);
    // The page object is what the back answers; the cast lets this spec build on the
    // declaration of today, which still types the answer as an array.
    api.getDeployments.and.returnValue(of(page) as any);
    api.deleteDeployment.and.returnValue(of(undefined));

    await TestBed.configureTestingModule({
      declarations: [ DeploymentListComponent ],
      imports: [
        TranslateTestingModule,
        DeploymentModule,
        HttpClientTestingModule,
        RouterTestingModule,
        NoopAnimationsModule,
      ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: {}
        },
        {
          provide: ActivatedRoute,
          useValue: {
            data: of({deployments: [], resources: [], computeTypes: []}),
            snapshot: {}
          }
        },
        { provide: DeploymentApiService, useValue: api },
        { provide: ConfirmDialogService, useValue: { confirm: () => of(true) } },
      ]
    })
    .compileComponents();
  });

  beforeEach(() => {
    // delete() formats the date in the current language; en is built into Angular.
    TestBed.inject(TranslateService).use('en');
    fixture = TestBed.createComponent(DeploymentListComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  function paginator(): MatPaginator | null {
    const element = fixture.debugElement.query(By.directive(MatPaginator));
    return element ? element.componentInstance as MatPaginator : null;
  }

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('asks the back for the first page of 25 on open', () => {
    expect(api.getDeployments).toHaveBeenCalledWith(0, 25);
  });

  it('shows the deployments of the page and a paginator of 25 over the total', () => {
    fixture.detectChanges();

    expect(fixture.nativeElement.querySelectorAll('mat-row').length).toBe(2);
    const p = paginator();
    expect(p).withContext('a mat-paginator on the deployment list').not.toBeNull();
    expect(p?.pageSize).toBe(25);
    expect(p?.length).toBe(60);
  });

  it('asks for the next page when the paginator moves', () => {
    const p = paginator();
    expect(p).withContext('a mat-paginator on the deployment list').not.toBeNull();

    p?.nextPage();

    expect(api.getDeployments).toHaveBeenCalledWith(1, 25);
  });

  it('reloads the page it shows after a delete', () => {
    api.getDeployments.calls.reset();

    component.delete(deployment(2, 'launch'));

    expect(api.deleteDeployment).toHaveBeenCalledWith(2);
    expect(api.getDeployments).toHaveBeenCalledTimes(1);
    expect(api.getDeployments.calls.mostRecent().args).toEqual([0, 25]);
  });
});
