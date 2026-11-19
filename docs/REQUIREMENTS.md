# ToDone — Requirements

Source of truth for the must-have feature set. Written by David; design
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

The application has exactly three levels:

- **Lists** – top-level containers.
- **Tasks** – items within a list.
- **Subtasks** – one level of children beneath a task.

Example:

```
Groceries (List)
  Shoprite (Task)
    Banana (Subtask)
    Milk (Subtask)
    Eggs (Subtask)
  Costco (Task)
    Paper Towels (Subtask)
    Laundry Detergent (Subtask)
```

No additional nesting beyond subtasks is permitted.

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

### C. Task management

- Create, edit, complete, uncomplete, and delete tasks.
- Tasks belong to exactly one list.
- Tasks have a title and optional description.
- Tasks can be reordered within their parent list.
- Completed tasks should be visually distinguishable.
- Support adding subtasks to any task.
- Only one level of subtasks is allowed.
- Subtasks support the same basic operations as tasks.
- Tasks and subtasks can be independently completed.

### D. Dates and reminders

Every task and subtask must support:

- Optional due date.
- Optional reminder date/time.
- Due date and reminder date must be independent (a task can have a due date
  without a reminder, a reminder without a due date, both, or neither).
- Edit or remove existing reminders.
- Support recurring reminders in the future (see Should Have).
- Reminders should be designed to work offline wherever the platform permits.

**Important:** the PWA must not assume that an iPhone can reliably schedule
arbitrary local notifications while offline. Notification capabilities and
limitations must be documented. Provide an in-app reminder view as a fallback.

### E. Subtask bulk operations

When viewing a task that contains subtasks:

- Provide an option to check all subtasks.
- Provide an option to uncheck all subtasks.
- Provide an UNDO option after bulk operations.
- Bulk operations affect only the subtasks of the selected parent task.
- The parent task displays its completion status based on its subtasks.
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
