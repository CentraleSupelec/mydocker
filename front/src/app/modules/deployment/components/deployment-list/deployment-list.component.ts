import { Component, OnInit, ViewChild } from '@angular/core';
import { ActivatedRoute } from "@angular/router";
import { IDeployment } from "../../interfaces/deployment";
import { ISession } from "../../../shell/interfaces/session";
import { DeploymentApiService } from "../../services/deployment-api.service";
import { ConfirmDialogService } from "../../../utils/confirm-dialog/confirm-dialog.service";
import { formatDate } from "@angular/common";
import { catchError, map, mergeMap, switchMap } from "rxjs/operators";
import { filter } from "rxjs/operators";
import { EMPTY, merge, Subject } from "rxjs";
import { MatPaginator } from "@angular/material/paginator";
import { IOvhResource } from "../../../sessions-resources/interfaces/ovh-resource";
import { IComputeType } from '../../../compute-type/interfaces/compute-type';
import { TranslateService } from '@ngx-translate/core';

@Component({
  selector: 'app-deployment-list',
  templateUrl: './deployment-list.component.html',
  styleUrls: ['./deployment-list.component.css']
})
export class DeploymentListComponent implements OnInit {
  deployments: IDeployment[] = [];
  deploymentsSize: number | undefined;
  columnsToDisplay = ['type', 'startDateTime', 'courses', 'resources', 'description', 'action'];
  resources: IOvhResource[] = [];
  computeTypes: IComputeType[] = [];
  refresh$ = new Subject<void>();
  @ViewChild(MatPaginator, {static: true}) paginator: MatPaginator | undefined;
  private shownPageIndex = 0;

  constructor(
    private readonly activatedRoute: ActivatedRoute,
    private readonly deploymentApiService: DeploymentApiService,
    private readonly dialogConfirmService: ConfirmDialogService,
    private readonly translate: TranslateService
  ) { }

  ngOnInit(): void {
    this.activatedRoute.data.subscribe(
      data => {
        this.resources = data.resources;
        this.computeTypes = data.computeTypes;
      }
    );
    if (this.paginator) {
      const paginator = this.paginator;
      merge(
        this.refresh$,
        paginator.page
      ).pipe(
        switchMap(() => {
          const pageIndex = paginator.pageIndex;
          return this.deploymentApiService.getDeployments(pageIndex, paginator.pageSize).pipe(
            map(page => ({ pageIndex, page })),
            // A failed request keeps the rows shown and puts the paginator back on their page,
            // without ending the stream, so later page moves and deletes still load.
            catchError(() => {
              paginator.pageIndex = this.shownPageIndex;
              return EMPTY;
            })
          );
        })
      ).subscribe(
        ({ pageIndex, page }) => {
          this.shownPageIndex = pageIndex;
          this.deployments = page.content;
          this.deploymentsSize = page.totalElements;
        }
      );
      paginator.pageSize = 25;
      paginator.pageIndex = 0;
      this.refresh$.next();
    }
  }

  displayCourse(sessions: ISession[]): string {
    return sessions.reduce((acc, s, index) =>
      acc + (index === 0 ? '' : ', ') + s.course.title, ''
    );
  }

  delete(deployment: IDeployment) {
    this.dialogConfirmService.confirm({
      text: this.translate.instant('admin.resources_management.deployment.actions.delete_confirmation', {
        date: formatDate(deployment.startDateTime, 'd MMMM y', this.translate.currentLang),
        time: formatDate(deployment.startDateTime, 'hh:mm', this.translate.currentLang)
      })
    }).pipe(
      filter(confirm => confirm),
      mergeMap(() => this.deploymentApiService.deleteDeployment(deployment.id))
    ).subscribe(
      () => this.refresh$.next()
    );
  }

  findResource(resource: number): string | undefined {
    return this.resources.find(r => r.id === resource)?.type;
  }

  findComputeType(computeTypeId: number): string | undefined {
    return this.computeTypes.find(r => r.id === computeTypeId)?.displayName;
  }
}
