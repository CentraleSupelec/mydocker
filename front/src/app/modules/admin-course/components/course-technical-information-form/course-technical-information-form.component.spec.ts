import { ComponentFixture, TestBed } from '@angular/core/testing';
import { FormControl } from '@angular/forms';
import { CourseTechnicalInformationFormComponent } from './course-technical-information-form.component';
import { AdminCourseModule } from "../../admin-course.module";
import { NoopAnimationsModule } from "@angular/platform-browser/animations";
import { HttpClientTestingModule } from "@angular/common/http/testing";
import { TranslateTestingModule } from 'src/testing/translate-testing.module';
import { APP_CONFIG, IAppConfig } from '../../../../app-config';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';
import { of } from 'rxjs';
import { NgxPermissionsModule } from 'ngx-permissions';
import { IComputeType } from '../../../compute-type/interfaces/compute-type';

describe('CourseTechnicalInformationFormComponent', () => {
  let component: CourseTechnicalInformationFormComponent;
  let fixture: ComponentFixture<CourseTechnicalInformationFormComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      declarations: [ CourseTechnicalInformationFormComponent ],
      imports: [
        TranslateTestingModule,
        AdminCourseModule,
        NoopAnimationsModule,
        HttpClientTestingModule,
        NgxPermissionsModule.forRoot(),
      ]
    })
    .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(CourseTechnicalInformationFormComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  describe('image picked in the dialog', () => {
    const pick = (cluster: number | undefined) => {
      const dialog = TestBed.inject(MatDialog);
      spyOn(dialog, 'open').and.returnValue({
        afterClosed: () => of({
          dockerImage: { ports: [] },
          dockerImageBuild: { imageName: 'new:image', cluster },
        }),
      } as unknown as MatDialogRef<unknown>);
      component.openDialog();
    };

    let published: any;

    beforeEach(() => {
      component.computeTypes = [{ id: 7, cluster: { id: 1 } } as IComputeType];
      component.courseTechnicalForm.patchValue({ dockerImage: 'old:image', computeTypeId: 7 });
      component.registerOnChange((v: any) => published = v);
    });

    it('publishes the new image when the compute type stays', () => {
      pick(1);

      expect(published.dockerImage).toBe('new:image');
      expect(published.computeTypeId).toBe(7);
      expect(component.selectedImageClusterId).toBe(1);
    });

    it('publishes the new image for a build without a cluster', () => {
      pick(undefined);

      expect(published.dockerImage).toBe('new:image');
      expect(published.computeTypeId).toBe(7);
      expect(component.selectedImageClusterId).toBeNull();
    });

    it('clears a compute type from another cluster', () => {
      pick(2);

      expect(published.dockerImage).toBe('new:image');
      expect(published.computeTypeId).toBeNull();
    });
  });

  describe('run uid', () => {
    const runUid = () => component.courseTechnicalForm.get('runUid')!;

    it('accepts empty, uid and uid:gid', () => {
      for (const value of [null, '', '1000', '1000:100']) {
        runUid().setValue(value);
        expect(runUid().valid).withContext(String(value)).toBeTrue();
      }
    });

    it('rejects zero, leading zeros and malformed values', () => {
      for (const value of ['0', '0:0', '1000:0', '01000', '1000:', '1000:100:', 'abc']) {
        runUid().setValue(value);
        expect(runUid().valid).withContext(value).toBeFalse();
      }
    });

    it('is cleared when the student volume is turned off', () => {
      component.courseTechnicalForm.patchValue({ useStudentVolume: true, runUid: 'abc' });

      component.changeUseStudentVolume(false);

      expect(runUid().value).toBeNull();
      expect(runUid().valid).toBeTrue();
    });
  });

  // Conformance cases for the command port placeholder grammar. The back-end validator and
  // the Go substitution implement the same table; a change here belongs in all three at once.
  describe('command port validation', () => {
    const setCommandAndPorts = (command: string, mapPorts: number[]) => {
      component.courseTechnicalForm.get('command')?.setValue(command);
      component.courseTechnicalForm.get('ports')?.setValue(
        mapPorts.map((mapPort) => ({ mapPort }))
      );
    };

    const accepts = (command: string) => {
      setCommandAndPorts(command, [8080, 22]);
      expect(component.courseTechnicalForm.hasError('unknownCommandPorts')).toBeFalse();
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeFalse();
    };

    it('accepts a single quoted declared port', () => accepts("serve --port {{PORT['8080']}}"));

    it('accepts a double quoted declared port', () => accepts('serve --port {{PORT["8080"]}}'));

    it('accepts several declared ports', () => accepts("{{PORT['8080']}} {{PORT['22']}}"));

    it('accepts a command without a placeholder', () => accepts('sleep infinity'));

    it('accepts other placeholders', () => accepts('login {{USERNAME}} {{PASSWORD}} {{IP}}'));

    it('accepts an empty command', () => accepts(''));

    it('rejects an undeclared port', () => {
      setCommandAndPorts("serve --port {{PORT['9999']}}", [8080]);
      expect(component.courseTechnicalForm.getError('unknownCommandPorts').invalidPorts)
        .toEqual(['9999']);
    });

    it('rejects an unquoted placeholder as malformed', () => {
      setCommandAndPorts('serve --port {{PORT[8080]}}', [8080]);
      expect(component.courseTechnicalForm.getError('malformedCommandPorts').placeholders)
        .toEqual(['{{PORT[8080]}}']);
    });

    it('rejects mismatched quotes as malformed', () => {
      setCommandAndPorts('serve --port {{PORT[\'8080"]}}', [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a non numeric port as malformed', () => {
      setCommandAndPorts("serve --port {{PORT['http']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects an unterminated candidate', () => {
      setCommandAndPorts('serve --port {{PORT[8080', [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a candidate missing one closing brace', () => {
      setCommandAndPorts("serve --port {{PORT['8080']}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a bare opening candidate', () => {
      setCommandAndPorts('serve --port {{PORT[', [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a malformed candidate that follows a valid one', () => {
      setCommandAndPorts("{{PORT['8080']}} {{PORT[22", [8080, 22]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a port written with a leading zero', () => {
      setCommandAndPorts("serve --port {{PORT['08080']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a zero port', () => {
      setCommandAndPorts("serve --port {{PORT['0']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('treats the highest valid port as well formed', () => {
      setCommandAndPorts("serve --port {{PORT['65535']}}", [65535]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeFalse();
      expect(component.courseTechnicalForm.hasError('unknownCommandPorts')).toBeFalse();
    });

    it('rejects a port above the range', () => {
      setCommandAndPorts("serve --port {{PORT['65536']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a value that wraps a uint32', () => {
      setCommandAndPorts("serve --port {{PORT['4294975376']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('rejects a nested candidate', () => {
      setCommandAndPorts("{{PORT[{{PORT['8080']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
    });

    it('reports malformed placeholders before unknown ports', () => {
      setCommandAndPorts("{{PORT[8080]}} {{PORT['9999']}}", [8080]);
      expect(component.courseTechnicalForm.hasError('malformedCommandPorts')).toBeTrue();
      expect(component.courseTechnicalForm.hasError('unknownCommandPorts')).toBeFalse();
    });
  });

  describe('docker image reference validation', () => {
    const hash = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
    const accepted = [
      'nginx',
      'nginx:1.27',
      'gitlab-research.centralesupelec.fr:4567/my-docker-images/vnc-igv:latest',
      'registry.local/a/b/c:1.0',
      'localhost:5000/x',
      `nginx@sha256:${hash}`,
      `nginx:1.27@sha256:${hash}`,
    ];
    const refused = [
      ' nginx',
      'nginx ',
      'my image:1',
      'UPPER/Case',
      'gitlab-research.centralesupelec.fr:4567/my-docker-images/vnc-igv ',
    ];
    const run = (value: string) =>
      component.dockerImageValidator(new FormControl(value));

    accepted.forEach((value) =>
      it(`accepts "${value}"`, () => expect(run(value)).toBeNull())
    );

    refused.forEach((value) =>
      it(`refuses "${value}"`, () =>
        expect(run(value)).toEqual({ dockerImageFormat: true }))
    );

    it('leaves the empty value to the required validator', () => {
      expect(run('')).toBeNull();
      expect(component.courseTechnicalForm.get('dockerImage')?.hasError('required')).toBeTrue();
    });
  });
});

// save_student_work_enabled retires the rsync save and the submission it fed. It must not reach
// the work volume: the volume is a plain per-environment mount, configured through the same
// checkbox, and gating it here once left every platform unable to set one up at all.
describe('CourseTechnicalInformationFormComponent work volume gating', () => {
  async function renderWithSaveEnabled(
    saveStudentWorkEnabled: boolean
  ): Promise<ComponentFixture<CourseTechnicalInformationFormComponent>> {
    await TestBed.configureTestingModule({
      declarations: [ CourseTechnicalInformationFormComponent ],
      imports: [
        TranslateTestingModule,
        AdminCourseModule,
        NoopAnimationsModule,
        HttpClientTestingModule,
        NgxPermissionsModule.forRoot(),
      ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: { save_student_work_enabled: saveStudentWorkEnabled } as IAppConfig,
        },
      ],
    })
    .compileComponents();

    const fixture = TestBed.createComponent(CourseTechnicalInformationFormComponent);
    // The size and path fields only appear once the volume itself is asked for.
    fixture.componentInstance.courseTechnicalForm.get('saveStudentWork')?.setValue(true);
    fixture.detectChanges();
    return fixture;
  }

  const volumeFields = (fixture: ComponentFixture<CourseTechnicalInformationFormComponent>) => ({
    size: fixture.nativeElement.querySelector('input[formcontrolname="workdirSize"]'),
    path: fixture.nativeElement.querySelector('input[formcontrolname="workdirPath"]'),
    submit: fixture.nativeElement.querySelector('mat-checkbox[formcontrolname="allowStudentToSubmit"]'),
  });

  it('offers the volume size and path when saving is disabled', async () => {
    const fields = volumeFields(await renderWithSaveEnabled(false));

    expect(fields.size).toBeTruthy();
    expect(fields.path).toBeTruthy();
  });

  it('offers the volume size and path when saving is enabled', async () => {
    const fields = volumeFields(await renderWithSaveEnabled(true));

    expect(fields.size).toBeTruthy();
    expect(fields.path).toBeTruthy();
  });

  it('withholds the submission checkbox when saving is disabled', async () => {
    expect(volumeFields(await renderWithSaveEnabled(false)).submit).toBeNull();
  });

  it('offers the submission checkbox when saving is enabled', async () => {
    expect(volumeFields(await renderWithSaveEnabled(true)).submit).toBeTruthy();
  });

  it('says nothing about the retired submission when saving is disabled', async () => {
    const fixture = await renderWithSaveEnabled(false);

    expect(fixture.nativeElement.textContent).not.toContain('save_student_work.retired');
  });
});

// The no-internet checkbox only shows where the platform has an internal overlay
// (no_internet_enabled); elsewhere the Go API refuses such a lab. The validator mirrors the back's
// three refusals, whose 400 carries no reason.
describe('CourseTechnicalInformationFormComponent no internet', () => {
  async function render(
    noInternetEnabled: boolean
  ): Promise<ComponentFixture<CourseTechnicalInformationFormComponent>> {
    await TestBed.configureTestingModule({
      declarations: [ CourseTechnicalInformationFormComponent ],
      imports: [
        TranslateTestingModule,
        AdminCourseModule,
        NoopAnimationsModule,
        HttpClientTestingModule,
        NgxPermissionsModule.forRoot(),
      ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: { no_internet_enabled: noInternetEnabled } as IAppConfig,
        },
      ],
    })
    .compileComponents();

    const fixture = TestBed.createComponent(CourseTechnicalInformationFormComponent);
    fixture.detectChanges();
    return fixture;
  }

  const checkbox = (fixture: ComponentFixture<CourseTechnicalInformationFormComponent>) =>
    fixture.nativeElement.querySelector('mat-checkbox[formcontrolname="noInternet"]');

  const httpPort = { mapPort: 8888, connectionType: 'HTTP', requiredToAccessContainer: true };
  const sshPort = { mapPort: 22, connectionType: 'SSH', requiredToAccessContainer: true };

  const setCourse = (
    fixture: ComponentFixture<CourseTechnicalInformationFormComponent>,
    noInternet: boolean,
    ports: object[],
    command = 'start-notebook.sh',
  ) => {
    const form = fixture.componentInstance.courseTechnicalForm;
    form.get('ports')?.setValue(ports);
    form.get('command')?.setValue(command);
    form.get('noInternet')?.setValue(noInternet);
    return form;
  };

  it('shows the checkbox where the platform enables it', async () => {
    expect(checkbox(await render(true))).toBeTruthy();
  });

  it('hides the checkbox elsewhere', async () => {
    expect(checkbox(await render(false))).toBeNull();
  });

  it('still shows it elsewhere for a course that has it on, so it can be cleared', async () => {
    const fixture = await render(false);
    fixture.componentInstance.courseTechnicalForm.get('noInternet')?.setValue(true);
    fixture.detectChanges();
    expect(checkbox(fixture)).toBeTruthy();
  });

  it('defaults to off', async () => {
    const fixture = await render(true);
    expect(fixture.componentInstance.courseTechnicalForm.get('noInternet')?.value).toBeFalse();
  });

  it('accepts a course with an HTTP port', async () => {
    const form = setCourse(await render(true), true, [httpPort, { ...sshPort, requiredToAccessContainer: false }]);
    expect(form.errors).toBeNull();
  });

  it('refuses a course without an HTTP port', async () => {
    const form = setCourse(await render(true), true, [{ ...sshPort, requiredToAccessContainer: false }]);
    expect(form.hasError('noInternetNoHttpPort')).toBeTrue();
  });

  it('refuses a required port that is not HTTP', async () => {
    const form = setCourse(await render(true), true, [httpPort, sshPort]);
    expect(form.getError('noInternetRequiredPorts')).toEqual({ ports: ['22 (SSH)'] });
  });

  it('refuses a port placeholder in the command', async () => {
    const form = setCourse(await render(true), true, [httpPort], "start --port {{PORT['8888']}}");
    expect(form.hasError('noInternetCommandPort')).toBeTrue();
  });

  it('checks nothing while the box is off', async () => {
    const form = setCourse(await render(true), false, [sshPort], "start --port {{PORT['22']}}");
    expect(form.hasError('noInternetNoHttpPort')).toBeFalse();
    expect(form.hasError('noInternetRequiredPorts')).toBeFalse();
    expect(form.hasError('noInternetCommandPort')).toBeFalse();
  });
});
