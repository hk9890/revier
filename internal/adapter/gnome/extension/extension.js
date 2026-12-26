// The revier button in the top bar. Every 10 seconds it runs `revier summary
// --json` and shows, for each agent state that has agents, its icon, its
// count and its word, then the panel status, where a segment with a value
// is a meter. Where the bar has no room for that, it gives up the words and
// then the last segments. It sits where the summary's position says, and moves
// there when that changes. A click runs `revier popup`, as the popup's key does.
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
// The words and a stale status are the bar's own text colour, faded: a
// colour of their own would not follow the shell's theme.
const WORD_OPACITY = 179;
const STALE_OPACITY = 115;
// STATES are the agent states in the order the TUI counts them, the one
// closest to needing you first, each with the summary's field and the TUI's
// word. A state's icon is the file revier-<field>-symbolic.svg: a symbolic
// icon takes the colour the stylesheet gives it.
const STATES = [
    {field: 'blocked', word: 'needs you'},
    {field: 'error', word: 'failed'},
    {field: 'done', word: 'done'},
    {field: 'working', word: 'working'},
    {field: 'idle', word: 'idle'},
    {field: 'unknown', word: 'unknown'},
];
// POSITIONS are the places of [ui] panel_position: the index in the top
// bar's box, and the box. -1 is the end of the box. Right is at index 0,
// where the shell puts a button that names no place.
const POSITIONS = {
    'right': [0, 'right'],
    'center-before-clock': [0, 'center'],
    'center-after-clock': [-1, 'center'],
    'left': [1, 'left'],
};
const DEFAULT_POSITION = 'right';
// lastPosition is the place the button had when it was last disabled. The
// shell disables the extension while the screen is locked and keeps this
// module, so after an unlock the button comes back where it was, not at the
// default until the first summary answers.
let lastPosition = DEFAULT_POSITION;
// METER_EM is the width of a meter's track in the stylesheet. In em, it grows
// with the desktop's text size, as the text beside it does.
const METER_EM = 2.73;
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

function naturalWidth(actor) {
    return actor.get_preferred_width(-1)[1];
}

export default class RevierExtension extends Extension {
    enable() {
        this._position = null;
        this._place(lastPosition);
        this._show(null);
        this._refresh();
        this._timeoutId = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, POLL_SECONDS, () => {
            this._refresh();
            return GLib.SOURCE_CONTINUE;
        });

        this._curtains = new Set();
        this._quiet = false;
        this._graceId = 0;
        this._refitId = 0;
        for (const box of [Main.panel._leftBox, Main.panel._centerBox, Main.panel._rightBox])
            box.connectObject('notify::allocation', () => this._refit(), this);
        global.display.connectObject('window-created', (_display, win) => this._watch(win), this);
        for (const actor of global.get_window_actors())
            this._watch(actor.meta_window);
    }

    // _place puts the button at position, a key of POSITIONS, and does
    // nothing where it is there already. The top bar places a button only as
    // it is added, so a move makes a new one in place of the old.
    _place(position) {
        if (position === this._position)
            return;
        this._button?.destroy();
        this._position = lastPosition = position;
        // No menu: a click runs the popup. A button made with no menu does
        // not handle a click itself - GNOME 50 switches its click gesture
        // off - so the handlers below do.
        this._button = new PanelMenu.Button(0.0, this.metadata.name, true);
        const box = new St.BoxLayout({style_class: 'revier-box'});
        this._states = new St.BoxLayout({style_class: 'revier-states'});
        this._segments = new St.BoxLayout({style_class: 'revier-segments'});
        box.add_child(this._states);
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
        const [index, side] = POSITIONS[position];
        Main.panel.addToStatusArea(this.uuid, this._button, index, side);
    }

    disable() {
        GLib.source_remove(this._timeoutId);
        this._timeoutId = 0;
        for (const box of [Main.panel._leftBox, Main.panel._centerBox, Main.panel._rightBox])
            box.disconnectObject(this);
        if (this._refitId)
            GLib.source_remove(this._refitId);
        this._refitId = 0;
        global.display.disconnectObject(this);
        for (const actor of global.get_window_actors())
            actor.meta_window.disconnectObject(this);
        this._curtains = null;
        this._loud();
        this._end();
        this._button.destroy();
        this._button = this._states = this._words = this._segments = this._position = null;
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

    // _show moves the button where the summary says, and draws it: '?'
    // for the counts where there is no summary or its error says they may
    // leave agents out (the command failed, printed no summary, or a host
    // here did not list). With no summary the button stays where it is.
    _show(summary) {
        if (summary && Object.hasOwn(POSITIONS, summary.position))
            this._place(summary.position);
        this._states.destroy_all_children();
        this._words = [];
        this._segments.destroy_all_children();
        const agents = summary?.error ? null : summary?.agents;
        if (!agents)
            this._states.add_child(this._label('?', 'revier-count'));
        for (const state of agents ? STATES : []) {
            const count = agents[state.field] ?? 0;
            if (count === 0)
                continue;
            const item = new St.BoxLayout({style_class: 'revier-state'});
            item.add_child(new St.Icon({
                gicon: Gio.FileIcon.new(this.dir.get_child(`revier-${state.field}-symbolic.svg`)),
                style_class: `revier-state-icon revier-${state.field}`,
                y_align: Clutter.ActorAlign.CENTER,
            }));
            item.add_child(this._label(String(count), 'revier-count'));
            const word = this._label(state.word, 'revier-word');
            word.opacity = WORD_OPACITY;
            item.add_child(word);
            this._words.push(word);
            this._states.add_child(item);
        }
        // With every count at 0 the button would be empty, and a click
        // would have nothing to land on.
        if (agents && this._states.get_n_children() === 0) {
            const none = this._label('no agents', 'revier-word');
            none.opacity = WORD_OPACITY;
            this._states.add_child(none);
        }
        const panel = summary?.panel;
        // A stale status drops its level's colour, so an old warning does
        // not read as a current one.
        for (const seg of panel?.segments ?? []) {
            const level = !panel.stale && LEVEL_CLASS[seg.level];
            const opacity = panel.stale ? STALE_OPACITY : 255;
            if (typeof seg.value !== 'number') {
                const label = this._label(seg.text, level ? `revier-segment ${level}` : 'revier-segment');
                label.opacity = opacity;
                this._segments.add_child(label);
                continue;
            }
            const meter = new St.BoxLayout({style_class: 'revier-meter', opacity, y_align: Clutter.ActorAlign.CENTER});
            meter.add_child(this._label(seg.text, 'revier-segment'));
            const track = new St.Widget({style_class: 'revier-meter-track', y_align: Clutter.ActorAlign.CENTER});
            const fill = new St.Widget({style_class: level ? `revier-meter-fill ${level}` : 'revier-meter-fill'});
            fill.style = `width: ${(METER_EM * seg.value).toFixed(2)}em;`;
            track.add_child(fill);
            meter.add_child(track);
            this._segments.add_child(meter);
        }
        this._fit();
    }

    // _fit gives the button the form the bar has room for. The words go
    // first, all together, since a row with some of them is hard to read, and
    // then the segments from the last one.
    _fit() {
        const segments = [...this._segments];
        const room = this._fitted = this._room();
        const fits = () => naturalWidth(this._button.container) <= room;
        for (const actor of [...this._words, ...segments])
            actor.show();
        if (fits())
            return;
        this._words.forEach(word => word.hide());
        while (segments.length > 0 && !fits())
            segments.pop().hide();
    }

    // _room is the width the button can take before the boxes of the top bar
    // meet. The shell centres the clock's box in the work area and gives the
    // sides what is left of it: a side box that needs more draws over the
    // clock.
    _room() {
        const {_leftBox: left, _centerBox: center, _rightBox: right} = Main.panel;
        const monitor = Main.layoutManager.primaryMonitor;
        if (!monitor)
            return Infinity;
        const area = Main.layoutManager.getWorkAreaForMonitor(monitor.index);
        const aside = Math.abs(2 * (area.x - monitor.x) + area.width - monitor.width);
        const width = monitor.width - aside;
        const box = this._button.container.get_parent();
        const others = naturalWidth(box) - naturalWidth(this._button.container);
        if (box === center)
            return width - 2 * Math.max(naturalWidth(left), naturalWidth(right)) - others;
        return (width - naturalWidth(center)) / 2 - others;
    }

    // _refit fits the button again once the room for it changed, as when the
    // display scale changes or another button comes. The boxes tell of the
    // button's own changes too, which leave the room as it is. They tell
    // during the layout, which nothing can change then, so it waits for the
    // end of it.
    _refit() {
        if (this._refitId || this._room() === this._fitted)
            return;
        this._refitId = GLib.idle_add(GLib.PRIORITY_DEFAULT, () => {
            this._refitId = 0;
            this._fit();
            return GLib.SOURCE_REMOVE;
        });
    }

    _label(text, styleClass) {
        return new St.Label({text, style_class: styleClass, y_align: Clutter.ActorAlign.CENTER});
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
