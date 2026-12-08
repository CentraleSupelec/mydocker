import { Component, Inject } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogRef } from "@angular/material/dialog";
import { TranslateService } from '@ngx-translate/core';
import { IServiceLogs, ITaskLog } from "../../shell/interfaces/container";
import { ClipboardSnackService } from "../../utils/snack-notification/clipboard-snack.service";
import { stripRegistryHost } from "../image-reference";

@Component({
  templateUrl: './log-dialog.component.html',
  styleUrls: ['./log-dialog.component.css']
})
export class LogDialogComponent {

  readonly imageReference: string;

  constructor(
    @Inject(MAT_DIALOG_DATA) public data: IServiceLogs,
    private readonly dialogRef: MatDialogRef<LogDialogComponent>,
    private readonly translate: TranslateService,
    private readonly clipboardSnackService: ClipboardSnackService,
  ) {
    this.imageReference = stripRegistryHost(this.data?.image);
  }

  copy() {
    this.clipboardSnackService.copyWithNotification(
      this.copyText(),
      this.translate.instant('container.logs.copied'),
    );
  }

  close() {
    this.dialogRef.close();
  }

  /** The log as the dialog shows it, as plain text in the interface language. */
  private copyText(): string {
    const lines = [
      `${this.translate.instant('container.logs.environment')} : ${this.data?.name}`,
      `${this.translate.instant('container.logs.image')} : ${this.imageReference}`,
    ];
    if (this.data?.omittedTasks > 0) {
      lines.push('', this.translate.instant('container.logs.omitted_tasks', { count: this.data.omittedTasks }));
    }
    const tasks = this.data?.tasks ?? [];
    if (!tasks.length) {
      lines.push('', this.translate.instant('container.logs.no_logs'));
    }
    tasks.forEach(task => lines.push('', ...this.taskLines(task)));
    return lines.join('\n');
  }

  private taskLines(task: ITaskLog): string[] {
    const header = this.translate.instant('container.logs.task_header', {
      node: task.node || this.translate.instant('container.logs.unknown_node'),
      slot: task.slot,
    });
    // The date is copied as the API sent it, so the pasted text does not depend on a time zone.
    const lines = [task.createdAt ? `${header} (${task.createdAt})` : header];
    if (task.truncated) {
      lines.push(this.translate.instant('container.logs.truncated'));
    }
    if (task.readError) {
      lines.push(this.translate.instant('container.logs.read_error', { reason: task.readError }));
    } else {
      const output = (task.logs ?? '').replace(/(\r?\n)+$/, '');
      if (output) {
        lines.push(output);
      }
    }
    return lines;
  }
}
