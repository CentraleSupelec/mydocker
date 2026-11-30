import { Component, forwardRef, Inject, Input, OnDestroy, OnInit } from '@angular/core';
import { APP_CONFIG, IAppConfig } from "../../../../app-config";
import {
  AbstractControl,
  ControlValueAccessor,
  FormBuilder,
  FormGroup,
  NG_VALIDATORS,
  NG_VALUE_ACCESSOR,
  ValidationErrors,
  Validator,
  ValidatorFn,
  Validators,
} from '@angular/forms';
import { IAdminCourse } from '../../interfaces/course';
import { Subject } from 'rxjs';
import { takeUntil } from 'rxjs/operators';
import { DockerImageApiService } from '../../../admin-docker-image/services/docker-image-api.service';
import { MatDialog } from '@angular/material/dialog';
import {
  DockerImageChoiceDialogComponent,
  DockerImageChoiceDialogReturnData,
} from '../docker-image-choice-dialog/docker-image-choice-dialog.component';
import { IComputeType } from '../../../compute-type/interfaces/compute-type';
import { ISlurmCluster } from '../../../slurm-cluster/interfaces/slurm-cluster';
import { DefaultCourseFormValuesService } from '../../services/default-course-form-values.service';
import { ConnectionType, IPort } from 'src/app/modules/ports-form/interfaces/port';
import { IClusterBasicInformaion } from 'src/app/modules/cluster/interfaces/cluster';

@Component({
  selector: 'app-course-technical-information-form',
  templateUrl: './course-technical-information-form.component.html',
  styleUrls: ['./course-technical-information-form.component.css'],
  providers: [
    {
      provide: NG_VALUE_ACCESSOR,
      useExisting: forwardRef(() => CourseTechnicalInformationFormComponent),
      multi: true,
    },
    {
      provide: NG_VALIDATORS,
      useExisting: forwardRef(() => CourseTechnicalInformationFormComponent),
      multi: true,
    },
  ],
})
export class CourseTechnicalInformationFormComponent
  implements OnInit, OnDestroy, ControlValueAccessor, Validator
{
  readonly courseTechnicalForm: FormGroup;
  private readonly destroy$ = new Subject<void>();
  @Input() computeTypes: Array<IComputeType> = [];
  @Input() clusters?: Array<IClusterBasicInformaion>;
  @Input() defaultComputeTypeId: number = 0;
  selectedImageClusterId: number | null = null;
  @Input() slurmClusters: Array<ISlurmCluster> = [];
  @Input() defaultSlurmClusterId: 'none' | number = 'none';

  get cpuIds(): number[] {
    return this.computeTypes
      ?.filter((computeType) => !computeType.gpu)
      .map((computeType) => computeType.id) ?? [];
  }

  constructor(
    formBuilder: FormBuilder,
    private readonly dockerImageApiService: DockerImageApiService,
    private readonly dialog: MatDialog,
    @Inject(APP_CONFIG) readonly config: IAppConfig,
  ) {
    this.courseTechnicalForm = formBuilder.group({
      ports: [[]],

      dockerImage: ['', [Validators.required, this.dockerImageValidator]],
      nanoCpusLimit: null,
      memoryBytesLimit: null,
      computeTypeId: null,
      slurmClusterId: null,
      command: null,

      saveStudentWork: false,
      workdirSize: null,
      workdirPath: null,
      allowStudentToSubmit: false,
      useStudentVolume: false,
      studentVolumePath: null,
      uid: null,
      // Same rule as the back: "uid" or "uid:gid", positive integers, or empty.
      runUid: [null, Validators.pattern(/^([1-9][0-9]*(:[1-9][0-9]*)?)?$/)],
      noInternet: false,

      displayOptions: formBuilder.control({}),
    }, {
      validators: [this.commandPortValidator, this.noInternetPortValidator]
    });
  }

  ngOnInit(): void {
    this.courseTechnicalForm.valueChanges
      .pipe(
        takeUntil(this.destroy$),
      )
      .subscribe((v) => {
        v.nanoCpusLimit = v.nanoCpusLimit * 1e9;
        v.memoryBytesLimit = v.memoryBytesLimit * 1e9;
        if (
          v.slurmClusterId === 'none' ||
          !this.cpuIds.includes(v.computeTypeId)
        ) {
          v.slurmClusterId = null;
        }
        this.propagateChange(v);
      });
    this.courseTechnicalForm.get('dockerImage')?.valueChanges
      .pipe(takeUntil(this.destroy$))
      .subscribe(() => {
        this.selectedImageClusterId = null;
      });
  }

  registerOnChange(fn: any): void {
    this.propagateChange = fn;
  }

  registerOnTouched(fn: any): void {}

  setDisabledState(isDisabled: boolean): void {
    if (isDisabled) {
      this.courseTechnicalForm.disable();
    } else {
      this.courseTechnicalForm.enable();
    }
  }

  validate(control: AbstractControl): ValidationErrors | null {
    if (this.courseTechnicalForm.invalid) {
      return { courseTechnicalErrors: this.courseTechnicalForm.errors };
    }
    return null;
  }

  writeValue(obj: IAdminCourse): void {
    this.courseTechnicalForm.setValue(
      DefaultCourseFormValuesService.getTechnicalValues(
        obj,
        this.defaultComputeTypeId,
        this.defaultSlurmClusterId,
        true
      )
    );

    this.changeSaveStudentWork(obj?.saveStudentWork);
  }

  private propagateChange = (_: any) => {};

  changeSaveStudentWork(checked: boolean) {
    if (checked) {
      this.courseTechnicalForm
        .get('workdirSize')
        ?.setValidators([Validators.required]);
      this.courseTechnicalForm
        .get('workdirPath')
        ?.setValidators([Validators.required]);
    } else {
      this.courseTechnicalForm.get('workdirSize')?.clearValidators();
      this.courseTechnicalForm.get('workdirPath')?.clearValidators();
      this.courseTechnicalForm.get('allowStudentToSubmit')?.setValue(false);
    }
    this.courseTechnicalForm.get('workdirSize')?.updateValueAndValidity();
    this.courseTechnicalForm.get('workdirPath')?.updateValueAndValidity();
  }

  changeUseStudentVolume(checked: boolean) {
    if (checked) {
      this.courseTechnicalForm
        .get('studentVolumePath')
        ?.setValidators([Validators.required]);
    } else {
      this.courseTechnicalForm.get('studentVolumePath')?.clearValidators();
      // The run uid is a student volume setting: a hidden value must neither be
      // saved nor keep the form invalid with no visible error.
      this.courseTechnicalForm.get('runUid')?.setValue(null);
    }
    this.courseTechnicalForm.get('studentVolumePath')?.updateValueAndValidity();
    this.courseTechnicalForm.get('uid')?.updateValueAndValidity();
  }

  ngOnDestroy(): void {
    this.destroy$.next();
  }

  openDialog() {
    this.dialog
      .open(DockerImageChoiceDialogComponent, {
        data: { clusters: this.clusters ?? [] },
      })
      .afterClosed()
      .subscribe((data: DockerImageChoiceDialogReturnData | undefined) => {
        if (data) {
          // Silent, or the dockerImage subscription would clear the cluster set just below.
          this.courseTechnicalForm.get('dockerImage')?.setValue(data.dockerImageBuild.imageName, { emitEvent: false });
          this.selectedImageClusterId = data.dockerImageBuild.cluster ?? null;
          this.courseTechnicalForm.get('ports')?.setValue(data.dockerImage.ports);
          const computeTypeId = this.courseTechnicalForm.get('computeTypeId')?.value;
          const selectedComputeType = this.computeTypes.find(computeType => computeType.id == computeTypeId);

          if (this.selectedImageClusterId != null && selectedComputeType?.cluster?.id != this.selectedImageClusterId) {
            this.courseTechnicalForm.get('computeTypeId')?.setValue(null);
          }
          // The parent hears this form only through the group's valueChanges: publish the final value.
          this.courseTechnicalForm.updateValueAndValidity();
        }
      });
  }

  /**
   * Canonical grammar for the port placeholder a course may use in its launch command:
   *
   *     {{PORT['<port>']}}   or   {{PORT["<port>"]}}
   *
   * The opening and closing quotes must match and the body must be a port written without a
   * leading zero and no larger than 65535. The back-end validator and the Go substitution
   * implement the same grammar,
   * so a change here belongs in all three at once.
   *
   * Leading zeros are refused rather than normalised: the Go side would resolve '08080'
   * numerically to 8080 while this validator compares it as text against the declared ports
   * and sees an unknown one, so the three would disagree about the same command.
   *
   * Validation works by candidate rather than by shape: every occurrence of the opening
   * {{PORT[ is a candidate, and a candidate that is not a canonical placeholder starting at
   * that exact offset is malformed. Matching a "malformed shape" instead would miss the
   * unterminated cases, {{PORT[8080 and {{PORT['8080']} and a bare {{PORT[, all of which the
   * Go side leaves in the command as literals.
   */
  private static readonly COMMAND_PORT_PREFIX = '{{PORT[';
  private static readonly COMMAND_PORT_SOURCE = /\{\{PORT\[(?:'([1-9][0-9]*)'|"([1-9][0-9]*)")\]\}\}/.source;
  /** How much of a malformed candidate to quote back to the user. */
  private static readonly CANDIDATE_EXCERPT_LENGTH = 32;
  /**
   * The grammar bounds the port by value as well as by shape. Without this a course could save
   * {{PORT['4294975376']}}, which the Go side narrowed to a uint32 and resolved as 8080,
   * substituting a port nobody asked for.
   */
  private static readonly MAX_PORT = 65535;

  private static readonly DOCKER_IMAGE_REFERENCE = new RegExp(
    String.raw`^(?:(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])(?:\.(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9]))*(?::[0-9]+)?/)?[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*(?::[\w][\w.-]{0,127})?(?:@[A-Za-z][A-Za-z0-9]*(?:[-_+.][A-Za-z][A-Za-z0-9]*)*:[0-9a-fA-F]{32,})?$`
  );

  // The value is stored as typed, so a stray space is an error, not something to trim.
  dockerImageValidator: ValidatorFn = (
    control: AbstractControl
  ): ValidationErrors | null => {
    const value = control.value;
    if (!value || typeof value !== "string") {
      return null;
    }
    return CourseTechnicalInformationFormComponent.DOCKER_IMAGE_REFERENCE.test(value)
      ? null
      : { dockerImageFormat: true };
  };

  commandPortValidator: ValidatorFn = (
    control: AbstractControl
  ): ValidationErrors | null => {
    const command: string = control.get('command')?.value;
    const ports: IPort[] = control.get('ports')?.value || [];

    if (!command || typeof command !== 'string') {
      return null;
    }

    const prefix = CourseTechnicalInformationFormComponent.COMMAND_PORT_PREFIX;
    const anchored = new RegExp(
      CourseTechnicalInformationFormComponent.COMMAND_PORT_SOURCE,
      'y'
    );

    const malformedPlaceholders: string[] = [];
    const referencedPorts: string[] = [];

    for (
      let index = command.indexOf(prefix);
      index !== -1;
      index = command.indexOf(prefix, index + prefix.length)
    ) {
      anchored.lastIndex = index;
      const match = anchored.exec(command);
      const port = match === null ? null : match[1] ?? match[2];

      if (port !== null && Number(port) <= CourseTechnicalInformationFormComponent.MAX_PORT) {
        referencedPorts.push(port);
      } else {
        malformedPlaceholders.push(
          command.slice(
            index,
            index + CourseTechnicalInformationFormComponent.CANDIDATE_EXCERPT_LENGTH
          )
        );
      }
    }

    if (malformedPlaceholders.length > 0) {
      return { malformedCommandPorts: { placeholders: malformedPlaceholders } };
    }

    const validPortKeys = new Set<string>();
    ports.forEach((p) => {
      if (p.mapPort != null) validPortKeys.add(p.mapPort.toString());
    });

    const invalidPorts = referencedPorts.filter((port) => !validPortKeys.has(port));

    return invalidPorts.length > 0
      ? { unknownCommandPorts: { invalidPorts } }
      : null;
  };

  /**
   * A lab without internet publishes no port: only HTTP ports, reached through the reverse proxy
   * by hostname, still work. Same three refusals as the back, which answers them with a 400 that
   * carries no reason: no HTTP port, a required port of another type, a port placeholder in the
   * command.
   */
  noInternetPortValidator: ValidatorFn = (
    control: AbstractControl
  ): ValidationErrors | null => {
    if (!control.get('noInternet')?.value) {
      return null;
    }
    const command: string = control.get('command')?.value;
    const ports: IPort[] = control.get('ports')?.value || [];
    const errors: ValidationErrors = {};

    if (typeof command === 'string'
      && command.includes(CourseTechnicalInformationFormComponent.COMMAND_PORT_PREFIX)) {
      errors['noInternetCommandPort'] = true;
    }
    if (!ports.some((port) => port.connectionType === ConnectionType.HTTP)) {
      errors['noInternetNoHttpPort'] = true;
    }
    const unreachable = ports
      .filter((port) => port.requiredToAccessContainer && port.connectionType !== ConnectionType.HTTP)
      .map((port) => `${port.mapPort} (${port.connectionType})`);
    if (unreachable.length > 0) {
      errors['noInternetRequiredPorts'] = { ports: unreachable };
    }
    return Object.keys(errors).length > 0 ? errors : null;
  };
}
