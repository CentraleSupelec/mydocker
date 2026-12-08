import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from "@angular/material/dialog";
import { CommonModule } from "@angular/common";

import { LogDialogComponent } from './log-dialog.component';
import { IServiceLogs, ITaskLog } from "../../shell/interfaces/container";
import { ClipboardSnackService } from "../../utils/snack-notification/clipboard-snack.service";
import { TranslateFrenchTestingModule } from 'src/testing/translate-testing.module';

import en from 'src/assets/i18n/en.json';
import fr from 'src/assets/i18n/fr.json';

// The copied text follows the plain-text layout written in front.TASK.md ("Copied text"). The
// labels come from the French catalogue (src/assets/i18n/fr.json), the same ones the dialog shows.

function taskLog(overrides: Partial<ITaskLog> = {}): ITaskLog {
  return {
    taskId: 'task-a',
    slot: 1,
    node: 'worker-01',
    createdAt: '2026-09-09T08:00:00Z',
    logs: 'first attempt',
    truncated: false,
    readError: '',
    ...overrides,
  };
}

describe('LogDialogComponent copy button', () => {
  let clipboardSnack: jasmine.SpyObj<ClipboardSnackService>;

  function render(data: IServiceLogs): ComponentFixture<LogDialogComponent> {
    clipboardSnack = jasmine.createSpyObj<ClipboardSnackService>('ClipboardSnackService', ['copyWithNotification']);
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      declarations: [LogDialogComponent],
      imports: [CommonModule, MatDialogModule, TranslateFrenchTestingModule],
      providers: [
        { provide: MAT_DIALOG_DATA, useValue: data },
        { provide: MatDialogRef, useValue: { close: () => undefined } },
        { provide: ClipboardSnackService, useValue: clipboardSnack },
      ],
    });
    const fixture = TestBed.createComponent(LogDialogComponent);
    fixture.detectChanges();
    return fixture;
  }

  function copyButton(fixture: ComponentFixture<LogDialogComponent>): HTMLButtonElement | null {
    return fixture.nativeElement.querySelector('.log-dialog__copy');
  }

  /** Presses the copy button and returns what was handed to the clipboard service. */
  function copiedText(data: IServiceLogs): string | undefined {
    const fixture = render(data);
    const button = copyButton(fixture);
    expect(button).withContext('the copy button is in the dialog').toBeTruthy();
    button?.click();
    fixture.detectChanges();
    return clipboardSnack.copyWithNotification.calls.mostRecent()?.args[0];
  }

  it('shows a "Copier le log" button, also when there is no log to copy', () => {
    const withLogs = render({ name: '42-7', image: 'ns/img', tasks: [taskLog()], omittedTasks: 0 });
    expect(copyButton(withLogs)?.textContent).toContain('Copier le log');

    const empty = render({ name: '42-7', image: 'ns/img', tasks: [], omittedTasks: 0 });
    expect(copyButton(empty)?.textContent).toContain('Copier le log');
  });

  it('copies the environment, the image and each task block with its header, as plain text', () => {
    const text = copiedText({
      name: '42-7',
      image: 'ns/img',
      tasks: [
        taskLog({ logs: 'first line\nsecond line\n' }),
        taskLog({ taskId: 'b', slot: 2, node: '', createdAt: null, logs: 'other attempt' }),
      ],
      omittedTasks: 0,
    });

    expect(text).toBe([
      'Environnement : 42-7',
      'Image : ns/img',
      '',
      'Nœud worker-01, tentative 1 (2026-09-09T08:00:00Z)',
      'first line',
      'second line',
      '',
      'Nœud nœud inconnu, tentative 2',
      'other attempt',
    ].join('\n'));
  });

  it('copies the image as the dialog shows it, without the registry host', () => {
    const text = copiedText({
      name: '42-7',
      image: 'harbor.centralesupelec.fr/mydocker-vd-pp/test-mailhog-2',
      tasks: [],
      omittedTasks: 0,
    });

    expect(text?.split('\n')[1]).toBe('Image : mydocker-vd-pp/test-mailhog-2');
  });

  it('says in the copied text which task was truncated, and only that one', () => {
    const text = copiedText({
      name: '42-7',
      image: 'ns/img',
      tasks: [
        taskLog({ logs: 'recent lines', truncated: true }),
        taskLog({ taskId: 'b', slot: 2, createdAt: null, logs: 'complete' }),
      ],
      omittedTasks: 0,
    });

    expect(text).toBe([
      'Environnement : 42-7',
      'Image : ns/img',
      '',
      'Nœud worker-01, tentative 1 (2026-09-09T08:00:00Z)',
      'Seules les dernières lignes sont affichées.',
      'recent lines',
      '',
      'Nœud worker-01, tentative 2',
      'complete',
    ].join('\n'));
  });

  it('says in the copied text that older attempts are not shown', () => {
    const text = copiedText({ name: '42-7', image: 'ns/img', tasks: [taskLog({ createdAt: null })], omittedTasks: 3 });

    expect(text).toBe([
      'Environnement : 42-7',
      'Image : ns/img',
      '',
      '3 tentatives plus anciennes ne sont pas affichées.',
      '',
      'Nœud worker-01, tentative 1',
      'first attempt',
    ].join('\n'));
  });

  it('copies the reason an attempt could not be read, in place of its output', () => {
    const text = copiedText({
      name: '42-7',
      image: 'ns/img',
      tasks: [taskLog({ createdAt: null, logs: '', readError: 'no such task' })],
      omittedTasks: 0,
    });

    expect(text).toBe([
      'Environnement : 42-7',
      'Image : ns/img',
      '',
      'Nœud worker-01, tentative 1',
      "La sortie de cette tentative n'a pas pu être lue : no such task",
    ].join('\n'));
  });

  it('copies the "no logs" line when there are no tasks', () => {
    const text = copiedText({ name: '42-7', image: 'ns/img', tasks: [], omittedTasks: 0 });

    expect(text).toBe([
      'Environnement : 42-7',
      'Image : ns/img',
      '',
      'Aucun log trouvé.',
    ].join('\n'));
  });

  it('keeps the lines of an attempt as they are, and drops only its trailing line breaks', () => {
    const text = copiedText({
      name: '42-7',
      image: 'ns/img',
      tasks: [taskLog({ createdAt: null, logs: '  indented\n\nafter a blank line\r\n\n' })],
      omittedTasks: 0,
    });

    expect(text?.endsWith('  indented\n\nafter a blank line')).toBeTrue();
  });

  it('confirms the copy with a toast through the clipboard service, once, in the interface language', () => {
    const fixture = render({ name: '42-7', image: 'ns/img', tasks: [taskLog()], omittedTasks: 0 });
    expect(copyButton(fixture)).toBeTruthy();

    copyButton(fixture)?.click();

    expect(clipboardSnack.copyWithNotification).toHaveBeenCalledTimes(1);
    expect(clipboardSnack.copyWithNotification.calls.mostRecent()?.args[1])
      .toBe('Log copié dans le presse-papier');
  });

  it('copies nothing until the button is pressed', () => {
    const fixture = render({ name: '42-7', image: 'ns/img', tasks: [taskLog()], omittedTasks: 0 });

    expect(copyButton(fixture)).toBeTruthy();
    expect(clipboardSnack.copyWithNotification).not.toHaveBeenCalled();
  });

  // The app compiles the catalogues with messageformat, where a placeholder is {name}. The three
  // keys below were written {{name}}, which that compiler leaves as "{name}" around the value: the
  // dialog showed "Nœud {worker-01}, tentative {1}". The copied text reuses these keys, so they
  // are corrected here (both languages) and the dialog is pinned to show the plain values.
  it('shows the task header, the read error and the omitted count without braces around values', () => {
    const fixture = render({
      name: '42-7',
      image: 'ns/img',
      tasks: [taskLog({ createdAt: null }), taskLog({ taskId: 'b', slot: 2, logs: '', readError: 'no such task' })],
      omittedTasks: 3,
    });
    const shown = (selector: string) => fixture.nativeElement.querySelector(selector)?.textContent.trim();

    expect(shown('.log-dialog__task-header')).toBe('Nœud worker-01, tentative 1');
    expect(shown('.log-dialog__read-error')).toBe("La sortie de cette tentative n'a pas pu être lue : no such task");
    expect(shown('.log-dialog__omitted')).toBe('3 tentatives plus anciennes ne sont pas affichées.');
  });

  it('writes the placeholders of the log keys as {name}, in both catalogues', () => {
    const logs = (catalogue: any) => catalogue.container.logs;

    expect(logs(fr).task_header).toBe('Nœud {node}, tentative {slot}');
    expect(logs(fr).read_error).toBe("La sortie de cette tentative n'a pas pu être lue : {reason}");
    expect(logs(fr).omitted_tasks).toBe('{count} tentatives plus anciennes ne sont pas affichées.');
    expect(logs(en).task_header).toBe('Node {node}, attempt {slot}');
    expect(logs(en).read_error).toBe("This attempt's output could not be read: {reason}");
    expect(logs(en).omitted_tasks).toBe('{count} earlier attempts are not shown.');
  });

  it('has the button label and the toast text in both catalogues', () => {
    const logs = (catalogue: any) => catalogue.container.logs;

    expect(logs(fr).copy).toBe('Copier le log');
    expect(logs(fr).copied).toBe('Log copié dans le presse-papier');
    expect(logs(en).copy).toBe('Copy log');
    expect(logs(en).copied).toBe('Log copied to the clipboard');
  });
});
