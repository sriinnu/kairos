# Commands and settings

Everything Kairos can do in the terminal. To set it up, see [Install](../README.md#install).

`kairos` stands for `.\kairos.exe` on Windows and `./kairos` on Mac and Linux, in the Kairos folder. To
leave out the path, add that folder to your `PATH`. Don't copy the program to another place, because it
looks for your hours next to itself. `kairos <command> --help` explains each command.

- [Work](#work)
- [Leave](#leave)
- [Leave accounts](#leave-accounts)
- [Holidays](#holidays)
- [Totals and projects](#totals-and-projects)
- [Correct entries](#correct-entries)
- [Export and reports](#export-and-reports)
- [Backup](#backup)
- [Another computer](#another-computer)
- [Browser](#browser)
- [Settings](#settings)
- [Where everything is saved](#where-everything-is-saved)

## Work

| Command | Short | What it does |
|---|---|---|
| `clockin [note]` | `in`, `ci` | Start work. `-p` project, `-t 08:45` if you started earlier |
| `switch <project>` | | Go on with another project |
| `clockout [minutes]` | `out`, `co` | End work. `-t 17:05` if you stopped earlier, minutes for a different lunch |
| `status` | `st`, `today` | Today so far |

```bash
kairos clockin "New landing page" -p "Website redesign"
kairos clockin -t 08:45 "Forgot to start"
kairos switch "Maple Studio"
kairos clockout          # takes off your usual lunch
kairos clockout 45       # takes off 45 minutes instead
```

Lunch comes off from lunchtime on, or after 6 hours of work at the latest. The
[extension guide](../extension/README.md#how-hours-are-counted) has all the rules.

## Leave

| Command | What it does |
|---|---|
| `vacation [date]` | Record vacation (`vac`) |
| `sick [date]` | Record sick leave |
| `timeoff [date]` | Record time off |
| `leave add <account> [date]` | Record a kind of leave that you added |
| `leave [year]` | List leave with the totals of the year |
| `leave delete <id>` | Delete one entry |

Without a date it is today, and without hours a full day.

| Option | |
|---|---|
| `--to 2027-02-05` | Last day. Weekends and holidays are skipped |
| `--hours 2.5` | A few hours |
| `--time 09:00-10:30` | From one time to another |
| `-n "note"` | A note |

```bash
kairos vacation 2027-02-01 --to 2027-02-05
kairos sick
kairos timeoff tomorrow --hours 2.5
```

- A full day is worth the hours planned for that day.
- Leave is shown next to worked hours, never mixed into them.
- Vacation and sick leave don't change the overtime balance. Time off uses it up.
- **If you work on a leave day**, that counts as work, and only the rest of the planned day is leave. With
  8 hours planned and 3 worked, 5 hours of vacation are used. Hours of sick leave that you enter
  yourself, such as a visit to the doctor, stay as they are.
- Leave with times is lowered only by work at the same time.

## Leave accounts

| Command | What it does |
|---|---|
| `accounts` | What is left, planned and taken |
| `accounts preset [country]` | Start with what is usual in a country, or list the countries |
| `accounts set <name>` | Add an account, or change its balance or rules |
| `accounts remove <name>` | Remove an account. Recorded leave stays |

```bash
kairos accounts preset US
kairos accounts set vacation --left 96
kairos accounts set "Casual leave" --yearly 8d --carry-max 0
```

Enter once what your company shows you. From that day on Kairos takes off leave and adds new leave.

| Option | |
|---|---|
| `--left 96` | What is left, in hours, or days and weeks such as `12d` and `2w` |
| `--on 2027-01-01` | The day that number is from |
| `--after-planned` | The number is already without planned leave. Enter that leave in Kairos first |
| `--earned 40` | The part earned so far this year |
| `--yearly 25d` | New leave a year |
| `--accrual monthly` | Added `yearly`, `monthly` or `none` |
| `--year-start 04-01` | First day of the leave year |
| `--carry-max 5d` | The most you can take into a new year |
| `--name "PTO"` | A new name |

The account for time off is the overtime balance itself, so there is only one number.

## Holidays

```bash
kairos holidays --country US               # choose once
kairos holidays --country DE --region BY   # with the holidays of a region
kairos holidays 2027
```

Nothing has to be worked on a holiday, and work on it is overtime. Dates are included from 2024 to 2031.
In the browser you can switch a holiday off or add your own.

## Totals and projects

| Command | Short | What it does |
|---|---|---|
| `week [date]` | `w` | A week, with the overtime balance. `week last` for the one before |
| `month` | `m` | This month |
| `range` | `report` | Any days: `-s 2026-12-01 -e 2026-12-15`, or the last 7 without dates |
| `projects [YYYY-MM]` | | Hours by project or client in a month |
| `history [months]` | | Summary of the archived months |

## Correct entries

`sessions` lists your recent entries with their IDs. The first eight characters are enough.

| Command | Short | What it does |
|---|---|---|
| `sessions` | `ls` | List recent entries |
| `edit [id]` | `e` | Change an entry, or the current one without an ID |
| `delete <id>` | `rm` | Show what goes, and delete it after you type `yes` |
| `undo` | | Bring back what you deleted last, also in the browser |
| `batch edit` | | Change several entries, chosen with `--ids` or `--date` |
| `batch delete` | | Show several entries, and delete them after you type `yes` |

`edit` and `batch edit` take `-n` note, `-p` project and `-b` break in minutes. `edit` also takes `-t` start and
`-e` end, and `batch edit --dry-run` only shows what would change.

```bash
kairos edit a052c6e0 -t 08:30 -e 17:00
kairos batch edit --date 2026-12-15 -p "Maple Studio" --dry-run
```

`batch` saves a copy of all your hours first and prints the command that brings them back.

## Export and reports

```bash
kairos export md -s 2026-12-01 -e 2026-12-31 -o december.md
kairos export csv -o hours.csv             # also json and html
kairos visualize week > week.svg           # a picture, also month
kairos visualize html -o report.html
```

On macOS and Linux, `-o` writes a private report (mode `0600`) and replaces an existing report
only after the new file is complete. Choose a regular file you own without links. On Windows,
Kairos creates the report with a protected access list and refuses to replace a shared file.
With shell redirection (`>`), the shell sets file permissions.

In CSV, Kairos prefixes formula-like text with an apostrophe so a spreadsheet treats it as text.
The apostrophe can be visible in a text editor. Your original notes and project names stay
unchanged. Use JSON for an exact copy of those strings.

HTML and Markdown reports display saved names and notes as text. Use a plain text
viewer for old or imported Markdown. Third-party viewers can load remote images
or open links in older files.

**Archive.** `archive auto` writes every past month to a Markdown file in `.kairos/history`, and
`archive month 2026-11` one month. `archive list` and `archive show 2026-11` read them again. `--clean` asks first. With it,
the entries of that month are then removed from the database, after a copy of everything is saved.
Leave and the overtime balance stay.

## Backup

```bash
kairos backup                              # save a copy now
kairos backup --folder "D:\Backup\Kairos"  # and always in a second folder too
kairos backup list
kairos backup restore 2027-02-01 # asks first; what you have now is saved first
```

The second folder has to exist already. Kairos also saves a copy on every day you use it. It keeps 14 days, and one copy for each of the last 12
months.

Restore makes a private local copy and checks that copy before replacing your hours. If the
check fails, the current database stays in place. Choose another backup or wait for sync to
finish and try again. Select a regular file. A successful restore keeps the previous database
in `backups/before-restore-*.db`.

## Another computer

```bash
kairos export all                          # one file with everything but API keys
kairos import <file>                       # shows what would happen
kairos import <file> --replace             # the same as in the file
kairos import <file> --merge               # adds it, and counts nothing twice
```

If the other computer has no hours yet, `import` brings them in right away. **Move data** on the dashboard
does the same, and takes the colors and reminders along.

Choose a regular `.kairos` file up to 16 MiB. You can transfer up to 10,000
[assistant notes](ai.md#saved-notes). Other lists can have up to 50,000 items each,
with 150,000 across all lists including breaks. Each text field or archived month can
hold up to 1 MiB. A transfer supports 1,200 archived months and 256 preferences of
up to 64 KiB each. JSON objects can have up to 50,000 fields, nested up to 64 levels.
The combined data must also fit so Kairos can save a copy for undo.

Project names can have up to 100 characters, including spaces in a transfer. If preview
rejects a name, shorten it on the source computer and export another copy. Browser status
keeps recent suggestions when the full list would make the reply too large. It skips
overlong names from older imports without changing the saved hours. If a browser view
still exceeds the reply limit, use `kairos projects` or `kairos export csv -o hours.csv`.

Keep custom leave accounts with their entries. Archived months containing HTML tags
or Markdown link syntax can block import. Keep your original backup, inspect the
named month as plain text on the source computer and remove the markup in a copy
before exporting again. Model and leave account names must be single-line text
without control characters. Unsupported timesheet display choices fall back to
the local defaults. You can change them again on the timesheet page.

If a transfer is rejected, the original stays on the source computer. Correct invalid
settings there and export again. For larger histories, keep a backup and use date ranges
with `kairos export md` for reports. Reports cannot be imported as transfers.
If saved preferences prevent startup, use `kairos backup restore <file>` with a known-good
database or `kairos import <file> --replace` with a trusted transfer. Both commands
can run before Kairos loads the saved preferences.

## Browser

| Command | What it does |
|---|---|
| `browser install` | Connect the extension to this Kairos. Run it again if you move the folder |
| `browser uninstall` | Disconnect it. Your hours stay |
| `dashboard` | Open the dashboard. `--browser edge` for another browser |

## Settings

The easiest place is **Settings** in the browser. In the terminal:

```bash
kairos config                              # show them
kairos setup --interactive                 # answer a few questions
kairos setup --goal 40 --timezone Europe/Vienna
```

They are saved in `.kairos/config.yaml`, which is created when you first change one. You can edit it by
hand:

```yaml
# Hours a week, and for each day from Monday to Sunday. The days must add up to
# the week, otherwise it is spread evenly over Monday to Friday
weekly_goal: 40
day_hours: [8, 8, 8, 8, 8, 0, 0]

# Lunch, and the days it is taken off
lunch_start: "12:00"
lunch_end: "12:30"
day_lunch: [true, true, true, true, true, true, true]

# A name such as Europe/Vienna, or an offset such as UTC+01:00
timezone: Europe/Vienna

# Leave that counts toward the week, [] for none
leave_toward_goal: [vacation, sick, time_off]

# Write past months to .kairos/history on their own
auto_archive: false
```

The settings for AI are in [AI and assistants](ai.md).

**Tab completion.** `kairos completion bash`, `zsh`, `fish` or `powershell` prints the script for your shell,
and `kairos completion --help` says where to put it.

## Where everything is saved

| In the folder `.kairos` | |
|---|---|
| `data.db` | Your hours, breaks, leave, holidays and projects (SQLite) |
| `config.yaml` | Your settings, and API keys if you add any |
| `backups` | Daily copies, and those from before an import, a clean-up or a batch change |
| `history` | Archived months |

Kairos uses the `.kairos` folder next to the program, or in a folder above it. Git leaves it out, so
your hours don't end up in a commit.

For a custom `DatabasePath`, choose a private folder you own. Kairos checks the path
before opening SQLite and leaves the permissions of a custom parent folder alone.
Avoid links, shared writable folders and extra access grants. On Windows, the database
folder must also keep new SQLite files private. Kairos refuses data files and folders
that grant access to other ordinary accounts.

If opening the database fails, quit Kairos and its browser host. Keep a backup of the
entire folder, including any SQLite journal files. Copy it to a private location,
update `DatabasePath` if needed and check `kairos status` before retiring the old copy.
