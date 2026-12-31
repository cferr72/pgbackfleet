# ADR 0014: Weekdays and date lists for backup windows

- Status: Proposed on 2026-12-31. Design for open point OP-6. Nothing is implemented.
- Context:
  - A backup window is a policy plus a daily local start and end. Rules such as "only at weekends", "not on the last working day of the month" or "longer on holidays" cannot be written.
  - `blackouts[]` can exclude single periods, but only as absolute instants for the whole fleet, and it cannot add time.
  - The scheduler works on UTC intervals and knows no calendar. The planning builder expands local windows ([Phase 2 design](../phase2-scheduler-design.md)). This can stay as it is.
- Proposed decision:
  1. Add optional keys to `backup_windows[]`, and named date lists under `calendars`:

     ```yaml
     calendars:
       bank-holidays:
         dates: ["2027-01-01", "2027-01-06"]
         complete_through: "2027-12-31"
     backup_windows:
       - {policy: daily, start: "22:00", end: "06:00", days: [mon, tue, wed, thu, fri], except: [bank-holidays]}
       - {policy: daily, start: "08:00", end: "20:00", only: [bank-holidays]}
     ```

  2. A window applies on a local date when all its keys allow that date: `days` lists the weekday, no `except` calendar contains the date, and at least one `only` calendar contains it. A missing key allows every date. Several windows of one policy add up, as today.
  3. The date is the local date on which the window starts, in the time zone of the policy. A window from Friday 22:00 to 06:00 with `days: [fri]` ends on Saturday, even if Saturday is a holiday.
  4. Dates are written out by the operator. `complete_through` is required and is the last date the list covers. If the horizon goes past it, the affected obligations are reported as `UNKNOWN` instead of treating later dates as normal days.
  5. A policy with windows stays restricted when none of them falls inside the horizon. Its jobs are unscheduled with a reason, never placed at any time.
  6. Nonexistent and ambiguous local times are still rejected, but only on dates on which the window applies.
  7. The keys need `schema_version: 2`. Unknown calendar names, invalid or duplicate dates, and unknown or empty weekday lists are configuration errors.
- Rejected:
  - Cron or iCalendar rules: they are hard to review, and need a parser and more rules for time zones and intervals.
  - Built-in or downloaded holidays: they differ by region and company, change over time, and would add a dependency or network access.
  - Calendars on `blackouts[]`: a blackout covers the whole fleet and has no time zone, so a local date has no clear meaning there.
- Not included:
  - Windows for one backup type, such as full backups only at weekends. A window applies to every job of its policy, so `days` alone does not provide this. It would be a separate key and decision.
  - Relative dates, such as the last working day of the month. They can be listed as dates.
- Consequences:
  - Existing configurations and their plans do not change.
  - Older versions reject a configuration with the new keys, because unknown keys are errors. They do not ignore the limits silently.
  - Fewer windows can make a policy impossible to meet, for example a 24-hour maximum age with weekend windows. The plan shows this as unscheduled jobs; the configuration check does not detect it.
  - Operators must extend the date lists, normally once a year.
- Tests needed: each key alone and combined, a window that crosses midnight into an excluded date, time changes on applied and skipped dates, a horizon past `complete_through`, a horizon without any window, and identical plans for configurations without the new keys.
