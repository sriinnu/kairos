# Texts for the Chrome Web Store and Microsoft Edge Add-ons

Upload `kairos-extension-<version>.zip` from `installers/build.sh` to both.
Pictures are in `images/`: five screenshots and two promotion pictures.

**Name:** Kairos (from the manifest)

**Short description:** from the manifest, at most 132 characters.

**Category:** Workflow & Planning (Chrome), Productivity (Edge). **Language:** English.

**Website:** https://github.com/sriinnu/kairos
**Support:** https://github.com/sriinnu/kairos/issues
**Privacy policy:** the public address of `privacy-policy.md`

**Search terms (Edge):** time tracker, work hours, timesheet, overtime, clock in, leave tracker, flextime

## Description

Start work with one click, and always know when you can leave.

IMPORTANT: Kairos needs its free program on your computer, for Windows 10 or later or macOS 13 or later. The extension shows you where to get it. It keeps your hours on your computer, so there is no account and no server.

TODAY
• Start and end work, lunch and breaks
• See your hours so far, without lunch, and the time you can leave
• See what is left of the week, with holidays and leave taken off

FIX IT LATER
• Correct a day, or add work and breaks you forgot
• Mark vacation, sick leave and time off, in days or hours
• Kairos asks when it looks like you forgot a break or the end

SEE THE WHOLE PICTURE
• Totals for a week, month or year, by project or client
• Overtime balance and leave accounts
• A full dashboard with charts and a calendar
• A timesheet to print or hand in as PDF or Excel

FOR YOUR COUNTRY AND YOUR CONTRACT
• Public holidays for almost every country, and your own festivals
• Different hours for each weekday, part-time and weekends
• 24-hour or AM/PM times, and the first day of the week you use

YOURS TO KEEP
• Everything stays on your computer, with daily backups
• Move all of it between Windows and Mac with one file
• Light, dark and six color palettes

Kairos is free and open source, by Sriinnu.

## Single purpose

Track the user's own work hours: start and end work, breaks and leave, and see the totals.

## Why each permission is needed

- **nativeMessaging:** The hours are kept by the Kairos program on the user's computer. The extension has no other way to read or save them. It talks only to the host `com.kairos.host`.
- **idle:** Notices that the computer was locked or unused during work, to ask if the user forgot a break or the end of work. Only times are kept, on the computer. The user can switch it off, and hours never change without a click.
- **storage:** Keeps the choices for colors, reminders and the timesheet, the times away, what the codes in imported timesheets mean, and the lunch chosen for the running session.
- **alarms:** Checks every 15 minutes whether work is running, for the toolbar badge, and wakes the extension when a reminder is due.
- **notifications:** Shows the reminders that the user can switch on or off: you can leave, you haven't started, work is still running.

**Remote code:** No. Everything, also the PDF reader (pdf.js), is in the package.

## Data use

The stores count data as handled even if it stays on the computer. Tick:

- **Health information**, because sick leave can be entered
- **Personally identifiable information**, because the timesheet can carry a name and employer
- **User activity**, to be on the safe side, because times without use of the computer are noticed

Tick none of: financial, authentication, personal communications, location, web
history, website content. Confirm all three statements: not sold, not used for
anything else, not used for credit.

## Note for the reviewer

This extension needs its companion program, because all data stays on the user's computer.

1. Download Kairos-Setup.exe from https://github.com/sriinnu/kairos/releases/latest and run it. No administrator rights and no account are needed.
2. Open the extension from the toolbar. Choose a country and press Continue.
3. Press "Start work". The chart button at the top opens the dashboard.

Without the program, the extension shows where to get it.
