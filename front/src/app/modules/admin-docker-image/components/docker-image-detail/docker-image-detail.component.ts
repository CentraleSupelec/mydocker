import { Component, OnInit } from '@angular/core';
import { ActivatedRoute } from "@angular/router";
import { IDockerImage } from "../../interfaces/docker-image";
import { IDockerImageBuild } from "../../interfaces/docker-image-build";
import { mergeMap, takeUntil } from "rxjs/operators";
import { DockerImageApiService } from "../../services/docker-image-api.service";
import { animate, state, style, transition, trigger } from "@angular/animations";
import { interval, Subject } from "rxjs";
import { BuildStatus } from "../../interfaces/build-status";
import { IContainer } from "../../../shell/interfaces/container";
import { MatDialog } from "@angular/material/dialog";
import { DockerImageBuildDetailDialogComponent } from "../docker-image-build-detail-dialog/docker-image-build-detail-dialog.component";
import { DockerImagePermissionDialogComponent } from "../../../permissions/components/docker-image-permission-dialog/docker-image-permission-dialog.component";
import { OpenLogDialogService } from "../../../log-dialog/open-log-dialog.service";
import { ClusterChoiceDialogReturnData, DockerImageClusterChoiceDialogComponent } from '../docker-image-cluster-choice-dialog/docker-image-cluster-choice-dialog.component';
import { ICluster } from 'src/app/modules/cluster/interfaces/cluster';
import { TranslateService } from '@ngx-translate/core';
import { SnackNotificationService } from "../../../utils/snack-notification/snack-notification.service";

@Component({
  selector: 'app-docker-image-detail',
  templateUrl: './docker-image-detail.component.html',
  styleUrls: ['./docker-image-detail.component.css'],
  animations: [
    trigger('detailExpand', [
      state('collapsed', style({ minHeight: '0', height: '0', overflow: 'hidden' })),
      state('expanded', style({ height: '*', paddingTop: '15px' })),
      transition('expanded <=> collapsed', animate('225ms cubic-bezier(0.4, 0.0, 0.2, 1)')),
    ]),
  ],
})
export class DockerImageDetailComponent implements OnInit {
  dockerImage: IDockerImage | null = null;
  dockerBuilds: IDockerImageBuild[] = [];
  clusters: ICluster[] = [];
  displayedColumns = ['status', 'buildId', 'updatedOn', 'action'];
  expandedElement: IDockerImageBuild | null = null;
  polling = false;
  loading = true;
  refresh$ = new Subject<void>();
  testContainer: IContainer | null = null;
  containerState: 'loading' | 'ready' | 'creation_error' | 'shutdown_error' | 'shutting_down' | null = null;

  private readonly stopPolling$: Subject<void> = new Subject<void>();
  private readonly stopContainerPolling$: Subject<void> = new Subject<void>();

  constructor(
    private readonly activatedRoute: ActivatedRoute,
    private readonly dockerImageApiService: DockerImageApiService,
    private readonly matDialog: MatDialog,
    private readonly openLogsDialogService: OpenLogDialogService,
    private readonly dialog: MatDialog,
    private readonly snackNotificationService: SnackNotificationService,
    private readonly translate: TranslateService,
  ) { }

  ngOnInit(): void {
    this.refresh$.pipe(
      mergeMap(() => {
        this.loading = true;
        return this.dockerImageApiService.getDockerImageBuild(<number>this.dockerImage?.id)
      })
    ).subscribe(
      dockerBuilds => {
        this.loading = false;
        this.dockerBuilds = dockerBuilds
        if (dockerBuilds[0]?.status !== BuildStatus.BUILDING) {
          this.stopPolling$.next()
          this.polling = false;
        }
      }
    )

    this.activatedRoute.data
      .subscribe(data => {
        this.dockerImage = data.docker_image
        this.clusters = data.clusters
        this.startPolling()
      });
  }

  createNewBuild() {
    this.dialog.open(DockerImageClusterChoiceDialogComponent, { data: { clusters: this.clusters } }).afterClosed()
      .subscribe(
        (data: ClusterChoiceDialogReturnData) => {
          if (data) {
            this.dockerImageApiService.buildDockerImage(<number>this.dockerImage?.id, { clusterId: data.cluster.id })
              .subscribe(
                () => this.startPolling()
              )
          }
        }
      )
  }

  stopBuild(element: IDockerImageBuild): void {
    this.dockerImageApiService.stopDockerImageBuild(<number>this.dockerImage?.id, element.id)
      .subscribe(
        () => {
          this.snackNotificationService.push(this.translate.instant('admin.docker_images.builds.stop_success'), 'success');
          this.refresh$.next();
        },
        error => {
          // a 409 means the build had already finished: the reload shows its real status
          this.snackNotificationService.push(this.translate.instant('admin.docker_images.builds.stop_error'), 'error');
          console.error(error);
          this.refresh$.next();
        }
      )
  }

  private startPolling() {
    this.polling = true;
    interval(3000).pipe(
      takeUntil(this.stopPolling$),
    ).subscribe(
      () => this.refresh$.next()
    )
  }

  testBuild(element: IDockerImageBuild): void {
    // stop precedent polling if exist
    this.stopContainerPolling$.next();
    this.testContainer = null;
    this.expandedElement = this.expandedElement === element ? null : element;
    if (this.expandedElement) {
      this.containerState = 'loading';
      this.dockerImageApiService.initTestDockerImageBuild(element.id)
        .pipe(
          mergeMap(() => interval(3000)),
          mergeMap(() => this.dockerImageApiService.getTestDockerImageBuild(element.id)),
          takeUntil(this.stopContainerPolling$),
        ).subscribe(
          container => {
            if (container) {
              if (container.status === 'OK') {
                this.testContainer = container;
                this.containerState = 'ready';
                this.stopContainerPolling$.next();
              } else if (container.status === 'KO') {
                this.containerState = 'creation_error';
                this.stopContainerPolling$.next();
              }
            }
          },
          error => {
            this.containerState = 'creation_error';
            this.stopContainerPolling$.next();
          }
        )
    } else {
      this.containerState = null;
    }
  }

  openDetailDialog(element: IDockerImageBuild) {
    this.matDialog.open(DockerImageBuildDetailDialogComponent, { data: element });
  }

  openShareDialog() {
    this.matDialog.open(DockerImagePermissionDialogComponent, {
      data: this.dockerImage,
      width: '1000px',
      maxWidth: '60%'
    });
  }

  fetchLogs(element: IDockerImageBuild) {
    this.dockerImageApiService.getLogs(element.id).subscribe(
      logs => this.openLogsDialogService.openDialog(logs)
    );
  }

  deleteEnv(element: IDockerImageBuild): void {
    this.containerState = 'shutting_down';
    this.dockerImageApiService.shutdownTestContainer(element.id)
      .pipe(
        mergeMap(() => interval(1000)),
        mergeMap(() => this.dockerImageApiService.getShutdownStatus(element.id)),
        takeUntil(this.stopContainerPolling$)
      )
      .subscribe(
        (status) => {
          if (status.isShutdown) {
            this.testContainer = null;
            this.containerState = null;
            this.expandedElement = null;
            this.stopContainerPolling$.next();
          } else if (status.error) {
            this.containerState = 'shutdown_error';
            this.stopContainerPolling$.next();
          }
        },
        () => {
          this.containerState = 'shutdown_error';
          this.stopContainerPolling$.next();
        }
      );
  }
}
