# Kairos browser extension

Start and end work from the browser toolbar, and see today's and this week's
hours without lunch. It uses the same database as the `kairos` command, so you
can switch between the two. Works in Chrome and Edge, version 123 or later.

- **Today**: start and end work, take lunch or a break, and see when you can leave.
  The week shows the planned hours, what holidays and leave take off, also on days
  to come, and how much is still to work on which day.
- **Days**: look at a past day, correct an entry, add work or breaks you never
  clocked, and mark vacation, sick leave, time off or your own holidays.
- **Totals**: a week, month or year, and **Save as Markdown** for a file with the
  total, months, weeks, every day and leave.
- **Projects**: give an entry a project or client, and switch while you work. Totals
  and the Markdown file then show the hours and the share of each.
- **Dashboard**: the chart button at the top opens a full page with all of this
  on a large screen. `kairos dashboard` opens it too.
- **Timesheet to hand in**: **Export** on the dashboard makes a clean sheet for a week or
  month, to print, save as PDF (A4 or US Letter) or open in Excel, with your name, your
  employer and lines for signatures if you like. The kind of leave, the names of your own
  holidays and your notes stay off it until you tick them. A sheet for one project shows
  only that work, for a client.
- **Import**: **Import PDF** on the dashboard reads a timesheet from your time
  system, on your computer. You check every day before it is saved, days that
  already have entries stay as they are, and one click undoes it. Works for lists
  with one row per day and English or German headings, not for scans.
- **Settings**: country, holidays, hours for the week or for each day, lunch time and the days it
  counts, overtime, projects, backup, reminders, light or dark, and a color palette.
- **Reminders**: when you can leave, when you haven't started 15 minutes after your
  usual time, and when you are still running an hour after your planned hours or
  since another day. Each comes once a day, while the browser is open.
- **Time away**: Kairos notices when the computer was locked, asleep or not used, and
  asks: was that a break, all of it lunch, or the end of work? It also suggests the
  first use of the day as a forgotten start. See below.
- **Work time limits**: a hint before a day or week gets too long, when a break is due,
  and when the rest until tomorrow gets short. The limits depend on your country and
  are yours to change. See below.

Point at a bar, a total or the toolbar icon for details.

## Install

**Windows:** run `Kairos-Setup.exe`. **Mac:** open `Kairos-for-Mac.zip` and follow
`Start here.txt`. The browser then opens with the last steps. Run a newer one to
update. Your hours stay, also when you remove Kairos.

Or by hand, with a Kairos folder of your own:

1. In the Kairos folder, connect Kairos to the browser:

   ```powershell
   .\kairos.exe browser install
   ```

   Check that the `Hours:` line shows the database you normally use. Without a
   ready-made `kairos.exe`, build it first with
   `go build -o kairos.exe ./cmd/kairos`. That needs only Go.

   On Mac or Linux, use `go build -o kairos ./cmd/kairos` and
   `./kairos browser install`.

2. Open `chrome://extensions` (or `edge://extensions`), turn on
   **Developer mode**, choose **Load unpacked** and pick this `extension` folder.

3. Pin Kairos to the toolbar. Alt+Shift+K opens it too, unless another
   extension already uses that shortcut.

Use the program and extension from the same release. The Mac installer pairs
them automatically. For a manual update, replace the whole extension folder and
the program, preserve your hours, then run `./kairos browser install` again.
Reload the Kairos card in your browser and check its version, including the
patch number. If you moved Kairos, load the new folder.

Installation checks the files against the program, then creates a private
`kairos-pairing.txt` in this folder. Anyone who can read that file can copy
the pairing. Never share the installed folder or serve it over HTTP. Distribute
the original download. If the pairing is lost or exposed, reinstall from a
verified download and reload the extension. Reinstalling invalidates the old
pairing. `browser uninstall` revokes access and leaves your hours alone.

On macOS, setup checks the program, extension, browser registration folders
and their parents for access control lists (ACLs). It rejects grants that
permit changes or pass read access to new private files, even if a separate
rule might restrict the grant. Read-only entries without file inheritance and
standard deny rules are fine. If setup reports an unsafe ACL, inspect the
named path with `ls -lde "/path/from/the/error"`. Use a fresh verified copy
in a private folder, or ask your Mac administrator to review a managed folder.
Avoid removing system ACLs. Reinstall and reload the extension after the fix.

## How hours are counted

- You can leave once the hours per day in **Settings** are worked, plus lunch and
  breaks. Start at 8:10 with 8.25 hours and 30 minutes of lunch: 16:55.
- Friday is what is left of the week after four days. 38.5 hours with 8.25 a day
  leaves 5.5. **Set each day separately** for part-time, free days or weekends.
- Lunch is taken off at lunchtime (12:00 to 12:30 unless you change it), even if
  you don't clock it. Before that, all your time counts as work. If you clock it
  and take longer, the longer time counts.
- After 6 hours of work lunch is taken off in any case, so also on days that start
  very early or after 12:00.
- Other breaks come on top of lunch. The part of a break that falls into lunchtime
  counts as lunch, unless you had lunch already. A break under half a minute is
  dropped.
- If you end work and start again after at least the length of lunch, that pause
  was your lunch and nothing more is taken off.
- A full day of leave is worth the hours planned for that day. When you change the
  plan, leave from this week on follows it and earlier leave stays as it was.
- New hours apply from the day you choose, this Monday unless you change it. Days
  before keep the hours they had. A later day works too, for hours that start
  next month.
- Nothing has to be worked on a holiday, or only half a day if you choose so. Work
  on it is overtime. Leave on a holiday isn't counted. Choose the country in
  **Settings**, and switch a holiday off if you work that day.
- The first start asks for the country and the hours. Which day the week starts on
  and 17:30 or 5:30 PM follow the country, and can be changed in **Settings**.
- Work on a day of leave counts as work, and only the rest is taken as leave. Hours
  of sick leave, such as a visit to the doctor, stay, and can have a start and an end. **Leave accounts** in
  **Settings** shows what is left and adds your own kinds of leave.
- Common hours for a country only fill in the form. Your contract decides.
- Vacation and sick leave don't change the overtime balance. Time off uses it up.
- The overtime balance is work and leave minus the planned hours of every day that
  is over. It starts in the week you first use it. In **Settings** you can start
  it earlier and add the hours from before. Work days with nothing recorded count
  as minus. Hours above today's plan are shown at once, missing ones tomorrow.
- A session belongs to the day it started. The week runs Monday to Sunday.
- A session left open from an earlier day is not counted until you give it an
  end time. The toolbar shows `!` until then.
- `kairos clockout` counts lunch and breaks the same way. It doesn't know a lunch
  that you changed with the + and - buttons, so end work in the browser then.

The settings are saved in `.kairos/config.yaml`, for the `kairos` command too.

## Time away

Kairos only asks. Nothing changes until you answer in the notification or on Today.

- It asks after 10 minutes locked or asleep, or 20 minutes without mouse and keyboard,
  because a call or reading on paper looks the same. Each question pops up once.
- Your usual lunch is no question. If the time away around lunch was at least 10
  minutes longer, Kairos asks whether all of it was lunch.
- After most of the day's hours, 90 minutes away or more may have been the end of work.
  A session still running from another day gets the time the computer was last used.
- The browser has to be open to notice a lock. If it was closed, Kairos only knows from
  when to when, and uses that for a forgotten end, not for breaks.
- This needs the browser's `idle` permission. It tells Kairos whether the computer is in
  use, idle or locked, and nothing about websites, programs or what you type.
- Only the times are kept, in this browser, until the next day or until the session ends.
  They are not in backups or in **Move data**. Switch off **Ask about time away** in
  **Settings** to stop it and delete them.

## Work time limits

Kairos fills in what is usual in your country, with a link to the source: 14 countries,
and the EU minimum for the other members. Where there is no limit, as in the United
States, or it depends on your award or province, nothing is filled in. Change or empty
every limit in **Settings**, **Work time limits**. They are hints, not legal advice.

- A hint comes 30 minutes before a limit, and an hour before the one for the week, once
  a day for each kind. If your planned hours are close to the limit, it only comes when
  you work longer than planned.
- Rest is counted from when you stop until your usual start. Work after midnight
  belongs to the day it began. A session that runs past midnight gets no hints until
  you end it.
- Lunch that Kairos takes off by itself counts as a break.
- Some laws count the average over several weeks. Vacation and sick leave don't lower
  it, public holidays do. It shows after 4 weeks of entries.
- The dashboard lists the days and weeks that were over a limit. It compares all of
  them with today's limits.

## Backup

Kairos saves a copy of your hours on every day you use it, before anything is
changed, in `.kairos/backups`. It keeps 14 days and one copy for each of the last 12
months. In **Settings** you can add a second folder, such as one in OneDrive, in
case the computer is lost. Today says so if a copy couldn't be saved. To go back, run
`kairos backup restore 2027-02-01 --force`; your current hours are saved first.
The settings in `config.yaml` are not part of the copy.

## Moving to another computer

**Move data** on the dashboard saves everything in one file: hours, breaks, leave,
holidays, projects, archived months, settings, colors and reminders. Open the same
page on the other computer and choose the file there. It works between Windows, Mac
and Linux, and back again.

- You see what is in the file first. If there is something on that computer already,
  you can make it the same as the file, or add the file to it. Nothing is counted
  twice. What was there is saved in `.kairos/backups` first, and one click undoes it.
- API keys and the backup folder stay on their computer. The file isn't encrypted.
- The computers don't update each other, so track on one at a time.
- `kairos export all` and `kairos import <file>` do the same, without the colors and
  reminders.

## Correcting past days

- Entries can't overlap, end before they start, or end in the future.
- An entry you add is marked "added later" and one you change is marked
  "edited", in the popup and in the Markdown file. `kairos edit` marks too.
- To change today's start while you are working, use **Change start** on Today.

## How it works

The browser starts `kairos` for each request and talks to it over native
messaging. There is no server or open port, and only this extension's ID is
allowed to connect. Code: `internal/browser` and `cmd/kairos/browser.go`.
