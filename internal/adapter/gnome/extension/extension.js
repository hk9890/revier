// The revier button in the top bar. Every 10 seconds it runs `revier summary
// --json` and shows the number of agents that wait for you (blocked, failed
// or done), the number at work, labelled "running",
// and the panel status. A click runs `revier popup`, as the popup's key does.
// Both run in a login shell, as the desktop keys do, so revier and the tools
// it starts are found on the PATH a terminal has.
//
// While a curtain of revier's is up, and for QUIET_GRACE_SECONDS after the
// last one closes, the shell's "is ready" notices are off: each window a
// restore opens maps under the focused curtain, is refused the focus, and
// would post one.

import Clutter from 'gi://Clutter';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import St from 'gi://St';

import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const POLL_SECONDS = 10;
// A login shell's profile can wait on a prompt or a mount for good, and the
// button would keep the last counts with no sign that they are old. So
// timeout ends a summary after TIMEOUT_SECONDS: it runs the shell in a
// process group of its own and kills the whole group, so a command the
// profile started ends too and lets go of the output pipe. A run that has
// still not answered after HUNG_SECONDS is dropped.
const TIMEOUT_SECONDS = 25;
const HUNG_SECONDS = 3 * POLL_SECONDS;
const SUMMARY_ARGV = ['timeout', '-k', '2', String(TIMEOUT_SECONDS), 'sh', '-lc', 'revier summary --json'];
const POPUP_ARGV = ['sh', '-lc', 'revier popup'];
const LEVEL_CLASS = {warning: 'revier-warning', critical: 'revier-critical'};
// The label and a stale status are the bar's own text colour, faded: a
// colour of their own would not follow the shell's theme.
const LABEL_OPACITY = 179;
const STALE_OPACITY = 115;
const ACTIVATE_KEYS = [Clutter.KEY_Return, Clutter.KEY_KP_Enter, Clutter.KEY_space];
// CURTAIN_CLASS is the class revier launches each curtain's terminal with.
const CURTAIN_CLASS = 'revier-curtain';
// An editor a restore opens can map its windows after the curtains close.
const QUIET_GRACE_SECONDS = 10;

// lastLine is the last line of out that is not empty: a login shell's profile
// can print before revier does.
function lastLine(out) {
    const lines = out.split('\n').map(l => l.trim()).filter(l => l !== '');
    return lines.length > 0 ? lines[lines.length - 1] : '';
}

export default class RevierExtension extends Extension {
    enable() {
        // No menu: a click runs the popup. A button made with no menu does
        // not handle a click itself - GNOME 50 switches its click gesture
        // off - so the handlers below do.
        this._button = new PanelMenu.Button(0.0, this.metadata.name, true);
        const box = new St.BoxLayout({style_class: 'revier-box'});
        this._waiting = new St.Label({style_class: 'revier-waiting', y_align: Clutter.ActorAlign.CENTER});
        this._running = new St.Label({style_class: 'revier-running', y_align: Clutter.ActorAlign.CENTER});
        this._runningLabel = new St.Label({text: 'running', style_class: 'revier-label', opacity: LABEL_OPACITY, y_align: Clutter.ActorAlign.CENTER});
        this._segments = new St.BoxLayout({style_class: 'revier-segments'});
        box.add_child(this._waiting);
        box.add_child(this._running);
        box.add_child(this._runningLabel);
        box.add_child(this._segments);
        this._button.add_child(box);
        // A primary click or a tap opens the popup: the press and the release
        // both on the button. The release of a press goes to the button even
        // where the pointer left it, so one off the button cancels the
        // click. Every other event goes on to the shell.
        this._pressed = false;
        this._button.connect('event', (_actor, event) => {
            switch (event.type()) {
            case Clutter.EventType.BUTTON_PRESS:
                this._pressed = event.get_button() === Clutter.BUTTON_PRIMARY;
                return Clutter.EVENT_PROPAGATE;
            case Clutter.EventType.TOUCH_BEGIN:
                this._pressed = true;
                return Clutter.EVENT_PROPAGATE;
            case Clutter.EventType.TOUCH_CANCEL:
                this._pressed = false;
                return Clutter.EVENT_PROPAGATE;
            case Clutter.EventType.BUTTON_RELEASE:
                if (event.get_button() !== Clutter.BUTTON_PRIMARY)
                    return Clutter.EVENT_PROPAGATE;
                return this._release(event);
            case Clutter.EventType.TOUCH_END:
                return this._release(event);
            }
            return Clutter.EVENT_PROPAGATE;
        });
        // Enter and space on the button, focused from the keyboard.
        this._button.connect('key-press-event', (_actor, event) => {
            if (!ACTIVATE_KEYS.includes(event.get_key_symbol()))
                return Clutter.EVENT_PROPAGATE;
            this._spawn(POPUP_ARGV);
            return Clutter.EVENT_STOP;
        });
        Main.panel.addToStatusArea(this.uuid, this._button);

        this._show(null);
        this._refresh();
        this._timeoutId = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, POLL_SECONDS, () => {
            this._refresh();
            return GLib.SOURCE_CONTINUE;
        });

        this._curtains = new Set();
        this._quiet = false;
        this._graceId = 0;
        global.display.connectObject('window-created', (_display, win) => this._watch(win), this);
        for (const actor of global.get_window_actors())
            this._watch(actor.meta_window);
    }

    disable() {
        GLib.source_remove(this._timeoutId);
        this._timeoutId = 0;
        global.display.disconnectObject(this);
        for (const actor of global.get_window_actors())
            actor.meta_window.disconnectObject(this);
        this._curtains = null;
        this._loud();
        this._end();
        this._button.destroy();
        this._button = null;
        this._waiting = this._running = this._runningLabel = this._segments = null;
    }

    // _release is the end of a press: a click where the press was on the
    // button and the release is on it too.
    _release(event) {
        const click = this._pressed && this._over(event);
        this._pressed = false;
        if (!click)
            return Clutter.EVENT_PROPAGATE;
        this._spawn(POPUP_ARGV);
        return Clutter.EVENT_STOP;
    }

    // _over reports whether the event happened over the button.
    _over(event) {
        const [x, y] = event.get_coords();
        const actor = global.stage.get_actor_at_pos(Clutter.PickMode.REACTIVE, x, y);
        return actor !== null && this._button.contains(actor);
    }

    // _refresh runs the summary. It skips the beat while the last run has
    // not answered, and drops a run that has not answered for HUNG_SECONDS,
    // so the next beat starts a new one.
    _refresh() {
        if (this._proc) {
            if (GLib.get_monotonic_time() - this._started < HUNG_SECONDS * GLib.USEC_PER_SEC)
                return;
            this._end();
            this._show(null);
            return;
        }
        let proc;
        try {
            proc = Gio.Subprocess.new(SUMMARY_ARGV,
                Gio.SubprocessFlags.STDOUT_PIPE | Gio.SubprocessFlags.STDERR_SILENCE);
        } catch (e) {
            this._show(null);
            return;
        }
        const cancellable = new Gio.Cancellable();
        this._proc = proc;
        this._procCancellable = cancellable;
        this._started = GLib.get_monotonic_time();
        proc.communicate_utf8_async(null, cancellable, (p, res) => {
            // disable() ran, and the actors are gone; or the run was dropped
            // as hung, and the button shows that already.
            if (cancellable.is_cancelled())
                return;
            this._proc = this._procCancellable = null;
            try {
                const [, stdout] = p.communicate_utf8_finish(res);
                this._show(p.get_successful() ? JSON.parse(lastLine(stdout)) : null);
            } catch (e) {
                this._show(null);
            }
        });
    }

    // _end drops the running summary: its read stops, so the shell lets go
    // of the pipe and the subprocess, and timeout gets SIGTERM, which it
    // passes on to its process group and follows with a kill after -k's
    // wait. A SIGKILL would end timeout alone and leave the group running.
    // A run that lasts HUNG_SECONDS has had its group killed by timeout
    // already.
    _end() {
        this._procCancellable?.cancel();
        this._proc?.send_signal(15);
        this._proc = this._procCancellable = null;
    }

    // _show draws a summary, and '?' for the counts where there is none or
    // its error says they may leave agents out: the command failed, printed
    // no summary, or a host here did not list.
    _show(summary) {
        this._segments.destroy_all_children();
        const agents = summary?.error ? null : summary?.agents;
        if (agents) {
            this._waiting.text = String(agents.waiting);
            this._waiting.visible = agents.waiting > 0;
            this._running.text = String(agents.working);
            this._runningLabel.visible = true;
        } else {
            this._waiting.visible = false;
            this._running.text = '?';
            this._runningLabel.visible = false;
        }
        const panel = summary?.panel;
        // A stale status drops its level's colour, so an old warning does
        // not read as a current one.
        for (const seg of panel?.segments ?? []) {
            const classes = ['revier-segment'];
            if (LEVEL_CLASS[seg.level] && !panel.stale)
                classes.push(LEVEL_CLASS[seg.level]);
            this._segments.add_child(new St.Label({
                text: seg.text,
                style_class: classes.join(' '),
                opacity: panel.stale ? STALE_OPACITY : 255,
                y_align: Clutter.ActorAlign.CENTER,
            }));
        }
    }

    // _watch hushes the notices when win is a curtain, and keeps them hushed
    // until the last curtain is gone. A window whose class is not set yet is
    // checked again when it is, or let go of when it closes first.
    _watch(win) {
        const wmClass = win.get_wm_class();
        if (wmClass === null) {
            win.connectObject(
                'notify::wm-class', () => {
                    win.disconnectObject(this);
                    this._watch(win);
                },
                'unmanaged', () => win.disconnectObject(this),
                this);
            return;
        }
        if (wmClass !== CURTAIN_CLASS)
            return;
        this._curtains.add(win);
        win.connectObject('unmanaged', () => this._curtainGone(win), this);
        this._hush();
    }

    _curtainGone(win) {
        win.disconnectObject(this);
        this._curtains.delete(win);
        if (this._curtains.size > 0 || !this._quiet)
            return;
        this._graceId = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, QUIET_GRACE_SECONDS, () => {
            this._graceId = 0;
            this._loud();
            return GLib.SOURCE_REMOVE;
        });
    }

    // _hush disconnects the shell's attention handler from the display. A
    // shell whose handler is not where 45 to 50 keep it is left as it is.
    // Whether the handler is connected is not asked: shell 45 has no way to
    // ask. So another extension that disconnects it too gets it back from
    // _loud.
    _hush() {
        if (this._graceId) {
            GLib.source_remove(this._graceId);
            this._graceId = 0;
        }
        const handler = Main.windowAttentionHandler;
        if (this._quiet || typeof handler?._onWindowDemandsAttention !== 'function')
            return;
        global.display.disconnectObject(handler);
        this._quiet = true;
    }

    // _loud connects the shell's own handler again, as the shell does. A
    // window marked while it was off is not posted: mutter signals a mark
    // once.
    _loud() {
        if (this._graceId) {
            GLib.source_remove(this._graceId);
            this._graceId = 0;
        }
        if (!this._quiet)
            return;
        const handler = Main.windowAttentionHandler;
        const onAttention = handler._onWindowDemandsAttention.bind(handler);
        global.display.connectObject(
            'window-demands-attention', onAttention,
            'window-marked-urgent', onAttention,
            handler);
        this._quiet = false;
    }

    _spawn(argv) {
        try {
            Gio.Subprocess.new(argv, Gio.SubprocessFlags.NONE);
        } catch (e) {
            console.error(`${this.metadata.name}: ${argv.join(' ')}: ${e.message}`);
        }
    }
}
