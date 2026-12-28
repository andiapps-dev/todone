<script lang="ts">
  // Short directions for using ToDone. Keep it short: what to tap or say, not how it works inside.
  import voice from '../../testdata/help-voice.json';
  import { ROLE_HELP } from '../lib/roles';
  import { app } from '../app.svelte';
  import ShortcutList from './ShortcutList.svelte';
  import TopBar from './TopBar.svelte';
</script>

<TopBar title="Help" back="#/" />

<div class="help">
  <p class="help-intro"><b>Start here:</b> type a task in the box at the bottom of a list. Say when in plain words (“Call mom tomorrow at 9am”) and ToDone sets the date. Tap the circle to finish a task, and press and hold a task for more.</p>

  <details class="card">
    <summary>Adding tasks</summary>
    <ul>
      <li>Type in the box at the bottom of a list and press <b>↑</b> or Enter.</li>
      <li>New things go on <b>top</b>, wherever they come from. Press and drag <b>⠿</b> to put them in your own order.</li>
      <li>Say when in plain words: “Call mom tomorrow at 9am”, “Bins every Tuesday”, “Pay rent next month”, “Gym tomorrow morning”, “Trash every other Tuesday”, “Dentist on 3 Dec 2027”, “Remind me to call mom Friday”. A preview shows what was understood; <b>Keep as typed</b> leaves your words as they are.</li>
      <li>For many at once, open the list's <b>⋯</b> menu: <b>Add several…</b> or <b>{app.user?.mealie ? 'Import…' : 'Import a checklist…'}</b> (inside a task, <b>Import here…</b>). Pasting several lines works too.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Adding by voice</summary>
    <p>Tap the <b>microphone</b> beside the add box and say a sentence. Start with “Add”, then what, then where.</p>
    <ul>
      {#each voice.examples as ex (ex.say)}
        <li>“{ex.say}” <span class="dim">→ {ex.list}{ex.under ? `, under ${ex.under}` : ''}</span></li>
      {/each}
    </ul>
    <p>With a date or a repeat:</p>
    <ul>
      {#each voice.dates as say (say)}<li>“{say}”</li>{/each}
    </ul>
    <ul>
      <li>To put something under a task (a shop, say), that task must be directly in the list and not ticked off.</li>
      <li>Name no list and it goes to the list you are in, or to <b>Inbox</b> from the home page.</li>
      <li>Say a category of your Inbox as the place, like “add the bike plan to look at later”, and it is filed there.</li>
      <li>If ToDone isn't sure, it puts it in your Inbox under <b>To review</b> with a reminder, rather than guess.</li>
      <li>On iPhone, if the microphone stops responding, tap the box and use the microphone on your keyboard.</li>
      <li>The Android phone and watch apps add by voice too.</li>
      <li>You can tell how it went without reading: <b>✓</b> added, <b>⚠</b> check To review in your Inbox, <b>⏳</b> saved to send later, <b>✕</b> not added, each with its own sound or buzz. The watch buzzes, without sound, and closes itself once the task is dealt with.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Working with tasks</summary>
    <ul>
      <li>Tap a task to open it: name, date, reminders, repeat, notes and link. On a phone the cursor is already in the name.</li>
      <li>New tasks go on top. The arrow button in the add box switches a list to the bottom. It is your own choice for that list, on all your devices and by voice.</li>
      <li>A task with subtasks opens its own page instead; <b>Details</b> is at the top of it.</li>
      <li>To add subtasks, tap the <b>›</b> at the end of a task and type.</li>
      <li>Press and hold a task (on a computer, right-click or <b>⋯</b>) to date, move, duplicate or delete it.</li>
      <li>To change several at once, choose <b>Select tasks</b> in the list's ⋯ menu, or press and hold a task and choose it there.</li>
      <li><b>☆</b> marks a task Important.</li>
      <li><b>Keep on top</b> holds a task above the others in its list, for everyone who shares it: press and hold the task (on a computer, right-click or <b>⋯</b>).</li>
      <li>To paste a list into a message, use <b>⋯ → List settings → Copy as text</b>. Inside a task, <b>⋯ → Copy tasks as text</b> copies just what is under it.</li>
      <li><b>⋯ → Sort</b> changes how you see a list, on all your devices; others on a shared list keep their own. Dragging in <b>My order</b> moves tasks for everyone.</li>
      <li>Use something a lot? Press and hold it and choose <b>Pin as shortcut</b>: it appears on the home screen (and at the left on a computer), on all your devices.</li>
      <li>Using a list again? When everything is done, <b>Start again</b> unticks it all. <b>⋯ → List settings → Duplicate list…</b> makes a fresh copy.</li>
      <li>Ticked tasks stay where they are. The list's <b>⋯</b> menu can hide them, and <b>⋯ → Done tasks</b> clears or unticks them all.</li>
      <li>Deleted something? Most things offer <b>Undo</b>, and <b>Trash</b> in the account menu keeps them for 30 days.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Sharing a list</summary>
    <ul>
      <li>Open your list, then <b>⋯ → Share… → Share &amp; people</b>. Type the person's name, choose what they can do, and tap <b>Share</b>.</li>
      <li>They need to have signed in to ToDone once.</li>
      <li>To send people a link to the list, use <b>⋯ → Share… → Share link</b>. Inside a task, <b>Share link</b> is on the first page of <b>⋯</b>. The link gives nobody access: only people on the list can open it.</li>
      <li><b>Editor</b>: {ROLE_HELP.editor}</li>
      <li><b>Helper</b>: {ROLE_HELP.helper}</li>
      <li><b>Viewer</b>: {ROLE_HELP.viewer}</li>
      <li>To give someone a task, open it and choose <b>Assigned to</b>.</li>
      <li><b>Recent activity</b>, in the account menu, shows who changed what in every list; <b>⋯ → List settings → List activity</b> shows it for one.</li>
      <li><b>History</b>, at the bottom of a task's details, shows every change to that task: who, when, and what it was before, with where it was moved and what happened to its subtasks. Your reminder changes are in it, seen only by you. It needs a connection.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Today, and who is shown</summary>
    <ul>
      <li><b>Today</b> has what is due or overdue, and anything with a reminder today. <b>Upcoming</b> is the next 7 days.</li>
      <li><b>Me</b> shows what is assigned to you, plus everything on lists only you use. Pick a name to see theirs.</li>
      <li>A task added while <b>Me</b> or a name is showing is given to that person.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Reminders and notifications</summary>
    <ul>
      <li>Open a task to add reminders, or press and hold it (right-click on a computer) and choose <b>Remind me</b>. Tap a reminder to change it. The bell at the top lists what is due.</li>
      <li>To be notified, open <a href="#/notifications">Settings → This device</a> and turn reminders on. iPhones need ToDone added to the Home Screen first.</li>
      <li>If you don't tick a task off, its reminder is sent again an hour later, up to 3 more times. Tick it off, snooze it, or turn this off or change the gap in <a href="#/settings">Settings → Your day</a>.</li>
      <li><a href="#/settings">Settings → Your day</a> sets your morning summary and quiet hours.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Saving links</summary>
    <ul>
      <li>On Android, install ToDone, then use <b>Share → ToDone</b> from any app.</li>
      <li>On a computer, set up the browser extension in <a href="#/settings/sharing">Settings → Connected apps</a>.</li>
      <li>Choose where they land there too.</li>
    </ul>
  </details>

  <details class="card">
    <summary>Keyboard shortcuts</summary>
    <p class="dim">On a computer. Press <kbd>?</kbd> anywhere to see them.</p>
    <ShortcutList />
  </details>

  <p class="dim small">ToDone works offline. What you change is sent when you're back on a connection. If something can't be saved (for example, you were removed from a list), ToDone says so and keeps your text until you dismiss it.</p>
  <p class="dim small">Using the app keeps you signed in. After 60 days without using it you sign in again, and a connection code not used for 90 days stops working.</p>
</div>
