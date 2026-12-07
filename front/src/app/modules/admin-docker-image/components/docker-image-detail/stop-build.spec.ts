import { ComponentFixture, discardPeriodicTasks, fakeAsync, TestBed, tick } from '@angular/core/testing';
import { HttpErrorResponse } from '@angular/common/http';
import { By } from '@angular/platform-browser';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { ActivatedRoute } from '@angular/router';
import { RouterTestingModule } from '@angular/router/testing';
import { NgxPermissionsModule, NgxPermissionsService } from 'ngx-permissions';
import { of, throwError } from 'rxjs';

import en from 'src/assets/i18n/en.json';
import fr from 'src/assets/i18n/fr.json';
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { APP_CONFIG } from '../../../../app-config';
import { SnackNotificationService } from '../../../utils/snack-notification/snack-notification.service';
import { AdminDockerImageModule } from '../../admin-docker-image.module';
import { BuildStatus } from '../../interfaces/build-status';
import { IDockerImage } from '../../interfaces/docker-image';
import { IDockerImageBuild } from '../../interfaces/docker-image-build';
import { DockerImageApiService } from '../../services/docker-image-api.service';
import { DockerImageDetailComponent } from './docker-image-detail.component';

/**
 * Stopping a build in progress from the image's build list. A "Stop" button
 * ([data-testid="stop-build"]) sits on a build in progress, for whoever may launch a build on the
 * image (the permissions that show "Create a new build"). Pressing it asks the back to stop that
 * build, tells the user how it went, and reloads the list: a build that was stopped, or that had
 * already finished, shows its real status.
 */
const IMAGE = { id: 7, name: 'my-image' } as IDockerImage;
const STOP = '[data-testid="stop-build"]';
const KEYS = [
  'admin.docker_images.builds.actions.stop',
  'admin.docker_images.builds.stop_success',
  'admin.docker_images.builds.stop_error',
];

function build(id: number, status: BuildStatus): IDockerImageBuild {
  return { id, status, buildErrors: '', logs: '', updatedOn: 1760000000000, imageName: '', cluster: 1 };
}

function lookup(catalogue: unknown, path: string): unknown {
  return path.split('.').reduce((node: any, key) => (node === undefined ? undefined : node[key]), catalogue);
}

describe('stopping a build in progress', () => {
  let api: jasmine.SpyObj<DockerImageApiService>;
  let fixture: ComponentFixture<DockerImageDetailComponent>;
  let snack: jasmine.Spy;

  function open(permissions: string[], builds: IDockerImageBuild[]): void {
    api.getDockerImageBuild.and.returnValue(of(builds));
    TestBed.inject(NgxPermissionsService).loadPermissions(permissions);
    fixture = TestBed.createComponent(DockerImageDetailComponent);
    fixture.detectChanges();
    tick(3000); // the first poll loads the builds
    fixture.detectChanges();
    tick();
    fixture.detectChanges();
  }

  beforeEach(async () => {
    api = jasmine.createSpyObj<DockerImageApiService>('DockerImageApiService', [
      'getDockerImageBuild',
      'stopDockerImageBuild',
      'buildDockerImage',
    ]);
    await TestBed.configureTestingModule({
      imports: [
        TranslateTestingModule,
        NoopAnimationsModule,
        AdminDockerImageModule,
        RouterTestingModule,
        NgxPermissionsModule.forRoot(),
      ],
      providers: [
        { provide: APP_CONFIG, useValue: {} },
        { provide: DockerImageApiService, useValue: api },
        { provide: ActivatedRoute, useValue: { data: of({ docker_image: IMAGE, clusters: [] }) } },
      ],
    }).compileComponents();
    snack = spyOn(TestBed.inject(SnackNotificationService), 'push');
  });

  it('shows the stop button on a build in progress only, to an administrator', fakeAsync(() => {
    open(['ROLE_ADMIN'], [build(3, BuildStatus.BUILDING), build(2, BuildStatus.ERROR), build(1, BuildStatus.OK)]);

    expect(fixture.debugElement.queryAll(By.css(STOP)).length).toBe(1);
    discardPeriodicTasks();
  }));

  it('shows the stop button to a user who may edit the image', fakeAsync(() => {
    open(['docker_image.7.edit'], [build(3, BuildStatus.BUILDING)]);

    expect(fixture.debugElement.queryAll(By.css(STOP)).length).toBe(1);
    discardPeriodicTasks();
  }));

  it('does not show the stop button to a user who may not launch a build', fakeAsync(() => {
    open(['docker_image.7.view'], [build(3, BuildStatus.BUILDING)]);

    expect(fixture.debugElement.queryAll(By.css(STOP)).length).toBe(0);
    discardPeriodicTasks();
  }));

  it('asks the back to stop that build, says it worked, and reloads the builds', fakeAsync(() => {
    api.stopDockerImageBuild.and.returnValue(of(undefined));
    open(['ROLE_ADMIN'], [build(42, BuildStatus.BUILDING)]);
    const button = fixture.debugElement.query(By.css(STOP));
    expect(button).not.toBeNull();
    const loadsBefore = api.getDockerImageBuild.calls.count();

    button.nativeElement.click();
    tick();

    expect(api.stopDockerImageBuild).toHaveBeenCalledOnceWith(7, 42);
    expect(snack).toHaveBeenCalledOnceWith('admin.docker_images.builds.stop_success', 'success');
    expect(api.getDockerImageBuild.calls.count()).toBe(loadsBefore + 1);
    discardPeriodicTasks();
  }));

  it('says it failed when the back refuses, and still reloads the builds', fakeAsync(() => {
    api.stopDockerImageBuild.and.returnValue(throwError(() => new HttpErrorResponse({ status: 409 })));
    spyOn(console, 'error');
    open(['ROLE_ADMIN'], [build(42, BuildStatus.BUILDING)]);
    const button = fixture.debugElement.query(By.css(STOP));
    expect(button).not.toBeNull();
    const loadsBefore = api.getDockerImageBuild.calls.count();

    button.nativeElement.click();
    tick();

    expect(snack).toHaveBeenCalledOnceWith('admin.docker_images.builds.stop_error', 'error');
    expect(api.getDockerImageBuild.calls.count()).toBe(loadsBefore + 1);
    discardPeriodicTasks();
  }));

  it('has the three texts in the French and English catalogues', () => {
    for (const key of KEYS) {
      for (const catalogue of [fr, en]) {
        const text = lookup(catalogue, key);
        expect(typeof text).withContext(key).toBe('string');
        expect(text).withContext(key).not.toBe('');
      }
      expect(lookup(fr, key)).withContext(key).not.toBe(lookup(en, key));
    }
  });
});
