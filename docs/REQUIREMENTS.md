# ToDone — Requirements

Source of truth for the must-have feature set. Written by the project's author; design
decisions that resolve ambiguities in it live in [DESIGN.md](DESIGN.md).

## 1. Product Overview

Build an offline-first, multi-user to-do list application designed primarily
for mobile devices (iOS and Android), with desktop browser support.

The application should be installable as a Progressive Web App (PWA), work
without an internet connection, and synchronize data automatically when
connectivity returns.

The application is intended for personal lists as well as collaborative lists
shared between family members.

### Core data hierarchy

The application has lists, and tasks that nest inside them up to **ten levels** deep:

- **Lists** – top-level containers.
- **Tasks** – items directly in a list (level 1).
- **Subtasks** – tasks nested under another task, down to level 10.

Example:

```
Birthday Party (List)
  Party preparation (Task, level 1)
    Day of the party (Subtask, level 2)
      At home (Subtask, level 3)
        Order 3 pies (Subtask, level 4)
        Napkins, plates, forks (Subtask, level 4)
      Pictures at the venue (Subtask, level 3)
  After the party (Task)
    Pick up the car (Subtask)
```

No nesting beyond the tenth level is permitted. (The limit was one level of subtasks until 2026-11-21, then three
levels below a task; both smaller limits were within the new one, so nothing was migrated. An earlier brief described
only List, Task and Subtask; ten levels is the decision.)

## 2. MUST HAVE — Core Functionality

Requirements for the initial release.

### A. User management

- Multiple registered users.
- Secure user authentication.
- Each user has their own account.
- Users can create and manage their own private lists.
- Users can access lists shared with them.
- Users should only see lists they own or have been given access to.
- Support user logout and account management.

### B. List management

- Create, edit, rename, and delete lists.
- Each list has a name.
- Lists are private by default.
- Users can have an unlimited number of lists.
- Users can share individual lists with other users.
- List ownership must be maintained separately from list membership.
- Shared lists should identify their owner and collaborators.
- A list's look (color and icon) is chosen by its owner and is the same for everyone on it; collaborators see it but
  cannot change it. Pinning and archiving a list stay personal.
- A finished task stays where it was ticked (struck through); there is no separate Done section and no choice about how
  done tasks show. Tidying is explicit: hide done tasks (a view on this device only), move them to the bottom of the level,
  uncheck all, or clear them, the last three with Undo and acting on the level being looked at.

### C. Task management

- Create, edit, complete, uncomplete, and delete tasks.
- Tasks belong to exactly one list.
- Tasks have a title and optional description.
- Tasks can be reordered within their parent list.
- Completed tasks should be visually distinguishable.
- Support adding subtasks to any task, down to the tenth level.
- Tasks nest at most ten levels deep.
- Subtasks support the same basic operations as tasks.
- Tasks and subtasks can be independently completed.
- A task can hold one saved web link (shared in, or added by hand), starred as Important, and moved to another list
  without losing any of that.
- **Parents and subtasks stay in step**: ticking a task ticks everything open under it, and unticking it unticks
  everything under it. Ticking the last open subtask also ticks the task it belongs to (and so on up the levels);
  unticking a subtask, or adding a new one, reopens a ticked parent. Deleting or moving away the last open subtask,
  or checking all under a task, finishes it too (not a repeating one). The toast says what else changed ("4 subtasks also
  done", "“Party” also done", "“Party” reopened") with one Undo for all of it. A repeating task moves to its next date
  instead. Lists are never marked complete this way. The rule is an invariant of the data (a task that has live
  subtasks, all done, is done; repeating tasks excepted): migration 011 applied it once to data written before it
  existed, with no author, so nobody is told someone finished a task.
- **Done** (a collapsed section of the Today view, after Today and Overdue): what was ticked off since midnight, newest first, from the data each device already holds; unticking reopens a task.
- **Quick actions** on any task without opening it: press and hold (touch) or right-click / the ⋯ button (desktop)
  to schedule, star, tick, duplicate, move (to any list, including the one it is in: to the top, or under any task), or delete.
- **Keep on top**: any open task or subtask can be kept above the others at its level, several at once, from its quick
  actions, the "This task" menu or Select tasks. It is the same for everyone on a shared list (editors set it). The kept
  ones are ordered among themselves by dragging, come first under every sort, and new tasks go below them. A finished
  one drops out until it is open again; a repeating one stays. Marked by an icon only.
- **Picking several tasks** ("Select tasks", in a list's ⋯ menu and each task's quick actions): tap to pick, then tick, schedule, star, move (up a level, under another task, or to another list) or delete
  them all at once, with **Select all** for everything showing. Every action has an Undo; Escape or ✕ cancels.
- **Repeating tasks**: a task can repeat every N days, weeks (on chosen weekdays), months (on chosen days) or years.
  Completing it moves it to its next date instead of finishing it, unticks its subtasks and offers Undo.
- **Assigned to** (shared lists only): a task can be given to the list owner, an editor or a helper, and a list can be
  narrowed to the tasks given to me. The server refuses anyone who cannot work on the list (a viewer, a stranger).
- **Roles on a shared list**: owner, editor, **helper** and viewer. A helper acts on the tasks that are already
  there (tick, assign, due date, notes) but cannot add, delete, rename, move or reorder them; a viewer can only look.
  The owner chooses the role per person, and a change reaches that person's screen by itself.
- **Reminders follow the task**: a reminder can be set for **the due day** (at the person's morning summary time) and then
  follows the due date when it changes, waiting while there is none. Ticking a repeating task moves the person's reminders
  on it to the next date too, with Undo, and the message says so.
- **Plain-words add**: a date, time or repeat typed into the add bar ("bins every tuesday", "call mom tomorrow at 9am")
  is understood, previewed, and applied; the same words work when dictated.

### D. Dates and reminders

Every task and subtask must support:

- Optional due date.
- Optional reminder date/time.
- Due date and reminder date must be independent (a task can have a due date
  without a reminder, a reminder without a due date, both, or neither).
- Edit or remove existing reminders.
- Support recurring reminders in the future (see Should Have).
- Reminders should be designed to work offline wherever the platform permits.
- **Morning summary**: one notification a day, at a time the person chooses (07:00 by default) in their own time zone, listing the tasks due today and how many are overdue. Sent only when something is due, only for tasks the person can see that are theirs (assigned to them, or on a list only they use), and never late.
- **Me**: the Everyone / Me choice (Today, Upcoming, Important, shared lists) shows under Me only what is assigned to the person, plus everything on lists only they use. A task added in a shared list while Me or a person is showing is assigned to that person. The Today, Upcoming and Important counts follow Me.

**Important:** the PWA must not assume that an iPhone can reliably schedule
arbitrary local notifications while offline. Notification capabilities and
limitations must be documented. Provide an in-app reminder view as a fallback.

### E. Subtask bulk operations

When viewing a task that contains subtasks:

- Provide an option to check all subtasks.
- Provide an option to uncheck all subtasks.
- Provide an UNDO option after bulk operations.
- Bulk operations affect everything nested under the selected task, at every level, and nothing else.
- A task with things under it displays how much of them is done, counting every level.
- Users can complete a parent task independently, without requiring individual
  completion of every subtask.

### F. Sorting and organization

- Sort tasks at the root list level.
- Sort subtasks independently within their parent task.
- Support manual drag-and-drop ordering.
- Support sorting alphabetically.
- Support sorting by due date.
- Support sorting by completion status.
- Sorting subtasks must not affect other tasks or lists.
- Preserve manual ordering across devices and synchronization.

### G. Offline-first functionality

This is a critical requirement.

- Application must launch without internet connectivity after initial
  installation.
- Previously synchronized lists must be available offline.
- Users can create lists, tasks, and subtasks offline.
- Users can edit and delete items offline.
- Users can complete and uncomplete tasks offline.
- Users can reorder items offline.
- Users can manage due dates and reminders offline.
- Changes must be stored locally.
- Changes must be queued for synchronization.
- Automatically synchronize when connectivity returns.
- Never lose locally created or modified data because of a connection failure.
- Clearly indicate whether the application is online, offline, or
  synchronizing.

### H. Multi-user synchronization and collaboration

- Synchronize lists, tasks, subtasks, completion states, ordering, and dates.
- Shared lists must synchronize between all authorized users.
- Changes made by one user should appear on other users' devices as soon as
  connectivity permits.
- Support offline modifications to shared lists.
- Handle simultaneous modifications without silently overwriting user data.
- Implement conflict detection and resolution.
- Prevent duplicate tasks during synchronization.
- Use stable unique identifiers for all entities.
- Synchronization must be incremental rather than requiring a complete
  database download every time.
- A person newly added to a list is told by a push notification (when they have notifications on and are not in quiet
  hours); the list also simply appears in their app.
- A person who is given a task by someone else is told by a push notification ("Kim gave you a task"; several at once in
  one sync become one message), under the same rules as the sharing notice, and by a short message while the app is
  open. Giving a task to yourself, clearing it, or repeating the same assignment tells no one.
- While the app is open, a short message says when someone else finishes a task on a shared list ("Kim finished
  “Dishes” in Chores"; several at once become one message). It can be switched off per device, never appears for a
  person's own edits or for a list's first fetch, and never replaces a message offering Undo.

### I. List counts and statistics

Each list should display:

- Total number of tasks.
- Number of completed tasks.
- Number of remaining tasks.
- Number of subtasks.
- Number of completed subtasks.
- Number of overdue tasks.
- Completion percentage.

Statistics update immediately when items are modified, including while
offline.

### J. Mobile user experience

- Mobile-first responsive design.
- Clean, simple interface optimized for iPhone.
- Installable as a PWA; support Add to Home Screen.
- Touch-friendly controls.
- Fast application startup.
- Minimal navigation required to add or complete a task.
- Clearly distinguish lists, tasks, and subtasks.
- Visual indicators for due dates, reminders, and completed items.
- Support light and dark themes.
- **Wide screens** (960px and up): lists and views in a resizable sidebar, the open list in the middle, and a task's
  details as a column beside it. Phones keep a single column.
- Long menus scroll within the screen instead of running off it.
