# Kairos privacy policy

Last changed: 23 December 2026

Kairos is a work-hours tracker by Sriinnu. It has two parts: a program on your
computer, and an extension for Chrome and Edge that shows it. **Kairos has no
server and no account. Your hours stay on your computer, and Sriinnu can't see them.**

## What Kairos keeps

Only what you enter or click:

- when you start and end work, lunch and breaks, with notes and names of projects or clients
- leave and its kind, such as vacation or sick leave, which can say something about your health
- your planned hours, country, holidays, overtime balance and leave accounts
- how you set up Kairos: colors, reminders, time format
- when the computer was locked or unused while you were working, to ask if you
  forgot a break or the end. Only the times, never what you did. You can switch
  this off in Settings under "Ask about time away"
- your name and employer, if you type them on the timesheet to hand in

The program keeps this in files in your own user folder, with daily backups next
to them. The colors, the reminders, the times away, the choices and
names for the timesheet, what the letters in imported timesheets mean and
the lunch of the running session are kept by your browser. The files are not
encrypted by Kairos.

Kairos doesn't read the pages you visit, your browsing history, your location or
your passwords. It has no ads, no tracking and no usage statistics.

## What it is used for

Only to count and show your hours, and to remind you. It isn't sold, and it isn't
used for ads, credit decisions or anything else.

## When something leaves your computer

Only when you do one of these:

- **You choose a second backup folder.** If it is a synced folder, such as OneDrive,
  that service gets the copy.
- **You export, print or move your data.** The file goes where you save it. It isn't
  encrypted. A timesheet goes to whoever you give it to.
- **You ask an AI question in the terminal** with `kairos ask`, `predict` or `analyze`.
  The normal setting is Ollama, which runs on your computer. If you enter a key for
  OpenAI, Anthropic or Google instead, your question and the hours, leave and notes needed to
  answer it go to that company, under its own privacy policy. The extension never does this.
- **You connect another program** with `kairos mcp`. It answers programs on your
  computer only, but what such a program does with the hours is up to it.

A PDF timesheet that you import is read on your computer.

If your browser syncs or your computer is managed by your employer, their rules
apply to your computer as they do to any other file on it.

## Seeing, changing and deleting it

You can see and change everything in Kairos, and take all of it with you with
**Move data**. Removing the extension or the program leaves your hours, so that
nothing is lost by accident. To delete them, delete the folder with your hours:

- Windows: `%LOCALAPPDATA%\Kairos`
- Mac: `~/Library/Application Support/Kairos`

If you had Kairos in a folder of your own before, they are in `.kairos` in that folder.

## The stores' rules

The use of information received from the extension's permissions adheres to the
Chrome Web Store User Data Policy, including the Limited Use requirements.

## Changes and questions

A change to this policy is published here with a new date, before it applies.
Questions: https://github.com/sriinnu/kairos/issues
