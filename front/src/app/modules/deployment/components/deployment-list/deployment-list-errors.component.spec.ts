import { ComponentFixture, TestBed } from '@angular/core/testing';
import { DeploymentListComponent } from './deployment-list.component';
import { DeploymentModule } from "../../deployment.module";
import { HttpClientTestingModule } from "@angular/common/http/testing";
import { HttpErrorResponse } from "@angular/common/http";
import { RouterTestingModule } from "@angular/router/testing";
import { APP_CONFIG } from "../../../../app-config";
import { ActivatedRoute } from "@angular/router";
import { of, throwError } from "rxjs";
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { NoopAnimationsModule } from "@angular/platform-browser/animations";
import { By } from "@angular/platform-browser";
import { MatPaginator } from "@angular/material/paginator";
import { DeploymentApiService } from "../../services/deployment-api.service";
import { ConfirmDialogService } from "../../../utils/confirm-dialog/confirm-dialog.service";
import { TranslateService } from "@ngx-translate/core";

describe('DeploymentListComponent when a page request fails', () => {
  let component: DeploymentListComponent;
  let fixture: ComponentFixture<DeploymentListComponent>;
  let api: jasmine.SpyObj<DeploymentApiService>;

  const deployment = (id: number) => ({
    id,
    type: 'launch' as const,
    updatedOn: 0,
    startDateTime: new Date(2026, 9, 20, 8, 0).getTime(),
    description: `recette-${id}`,
    cluster: 1,
    workers: [],
    sessions: [],
  });
  const firstPage = { content: [deployment(2), deployment(1)], totalElements: 60 } as any;
  const secondPage = { content: [deployment(30)], totalElements: 60 } as any;
  const serverError = () => throwError(new HttpErrorResponse({ status: 500 }));

  beforeEach(async () => {
    api = jasmine.createSpyObj<DeploymentApiService>('DeploymentApiService', ['getDeployments', 'deleteDeployment']);
    api.getDeployments.and.returnValue(of(firstPage));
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
        { provide: APP_CONFIG, useValue: {} },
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
    TestBed.inject(TranslateService).use('en');
    fixture = TestBed.createComponent(DeploymentListComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  function paginator(): MatPaginator {
    return fixture.debugElement.query(By.directive(MatPaginator)).componentInstance as MatPaginator;
  }

  it('keeps the shown rows and puts the paginator back on their page', () => {
    api.getDeployments.and.returnValue(serverError());

    paginator().nextPage();
    fixture.detectChanges();

    expect(paginator().pageIndex).toBe(0);
    expect(component.deployments).toEqual(firstPage.content);
    expect(fixture.nativeElement.querySelectorAll('mat-row').length).toBe(2);
  });

  it('still loads a page when the paginator moves after the server recovers', () => {
    api.getDeployments.and.returnValue(serverError());
    paginator().nextPage();
    api.getDeployments.and.returnValue(of(secondPage));
    api.getDeployments.calls.reset();

    paginator().nextPage();
    fixture.detectChanges();

    expect(api.getDeployments).toHaveBeenCalledOnceWith(1, 25);
    expect(paginator().pageIndex).toBe(1);
    expect(fixture.nativeElement.querySelectorAll('mat-row').length).toBe(1);
  });

  it('still reloads the page it shows after a delete', () => {
    api.getDeployments.and.returnValue(serverError());
    paginator().nextPage();
    api.getDeployments.and.returnValue(of(firstPage));
    api.getDeployments.calls.reset();

    component.delete(deployment(2));

    expect(api.deleteDeployment).toHaveBeenCalledWith(2);
    expect(api.getDeployments).toHaveBeenCalledOnceWith(0, 25);
  });
});
