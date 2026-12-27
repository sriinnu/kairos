<div align="center">
  <img src="logo.svg" alt="" width="112" height="112">
  <h1>Kairos</h1>
  <p><strong>Know your hours. Know when you can leave.</strong></p>
  <p>A work-hours tracker that lives in your browser toolbar and keeps your hours on your own computer.<br>
  Free and open source, for Windows, Mac and Linux.</p>
  <p>
    <a href="#install">Install</a> ·
    <a href="#what-it-does">What it does</a> ·
    <a href="#privacy">Privacy</a> ·
    <a href="docs/commands.md">Commands</a> ·
    <a href="docs/ai.md">AI</a>
  </p>
  <br>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.png">
    <img src="docs/images/dashboard-light.png" alt="The Kairos dashboard: the hours of today, when you can leave, and a chart with the hours of each day in December" width="900">
  </picture>
</div>

<br>

Click once when you start work. Kairos takes off lunch and breaks, counts the week and your
overtime, and tells you when your day is done. When you want more, there is a full dashboard,
and a command for everyone who prefers the terminal.

<div align="center">
  <br>
  <img src="docs/images/popup.png" alt="The Kairos popup in three color palettes: today with the End work button, a week with vacation and a holiday, and the totals by project" width="760">
  <br>
  <sub>Today, your days and your totals, in three of the six color palettes. All screenshots use fictional projects, hours and time off.</sub>
</div>

## What it does

**Every day**

- **Start, lunch, break, end**, each with one click. The terminal uses the same hours.
- **When you can leave**, with lunch and breaks already counted.
- **Reminders** when you can leave, or forgot to start or end work.
- **Time away.** When your computer was locked or not used, Kairos asks if that was a break.
- **Forgot something?** Correct any day later. Changed entries are marked as edited.

**Your time off**

- **Vacation, sick leave and time off**, as full days, hours, or from one time to another.
- **Leave accounts** that show what is left, planned and taken.
- **Work on a day off** counts as work, and only the rest is taken as leave.

**The bigger picture**

- **Overtime balance**, carried from week to week.
- **Projects and clients**, with the hours and share of each.
- **Work time limits** of your country, with a hint before a day gets too long or a break is due.
- **Dashboard** with charts, a calendar, all entries and your usual patterns.
- **Timesheet to hand in**, to print, save as PDF or open in Excel.
- **Export** to Markdown, CSV, JSON or HTML, and **import** from a PDF timesheet.
  Use text PDFs up to 10 MiB and 62 pages. Split dense or slow files into shorter periods.

<div align="center">
  <br>
  <img src="docs/images/calendar.png" alt="The calendar of a month, with a check mark on every day that meets its target, a vacation day and Christmas Day" width="760">
</div>

## Made for any country

The first start asks where you work and fills in what is common there. You can change all of it.

| | |
|---|---|
| **Holidays** | Public holidays of 247 countries and territories, Indian festivals, and your own days |
| **Working hours** | The same every day, a short Friday, part-time or weekends, with or without lunch |
| **Leave** | Starting points for 14 countries, or your own kinds of leave |
| **Dates and times** | 17:30 or 5:30 PM, and the day your week starts on |

Holidays that follow the moon, such as Eid, are estimates. The values for a country are starting
points, not legal advice: your contract decides.

## Install

Get the [latest macOS and Linux downloads](https://github.com/sriinnu/kairos/releases/latest).
On macOS open `Kairos.pkg`. On Linux extract the archive to a private folder under your home directory
and run `./kairos browser install` there. Follow step 2 below to load the extension.
The signed Windows installer is [coming soon](https://github.com/sriinnu/kairos/issues/11).

### Build from source

You need [Go](https://go.dev/dl/) 1.26 or later, [Git](https://git-scm.com/downloads), and Chrome or
Edge 123 or later.

**1. Get Kairos and connect it to your browser**

Windows, in PowerShell:

```powershell
git clone https://github.com/sriinnu/kairos.git
cd kairos
go build -o kairos.exe ./cmd/kairos
.\kairos.exe browser install
```

Mac or Linux, in a terminal:

```bash
git clone https://github.com/sriinnu/kairos.git
cd kairos
go build -o kairos ./cmd/kairos
./kairos browser install
```

Keep the executable and the unpacked extension together. Browser setup checks the
files and parent folders for links and write access by other users. On macOS
this includes access control lists (ACLs). If it refuses
a shared folder, extract a fresh verified copy into a private directory. Back up
your hours before moving them. Run `kairos browser install` again from the new folder
and load that copy of the extension. Installation checks the bundled files against
the program and creates a private pairing in `extension/kairos-pairing.txt`.
Keep the installed folder private. Share the original download instead.

**2. Add the extension**

Open `chrome://extensions` or `edge://extensions`, turn on **Developer mode**, choose
**Load unpacked**, and pick the `extension` folder inside `kairos`. After an update,
reload the Kairos card there and check that its version matches the download,
including the patch number.

**3. Pin Kairos to the toolbar and click it**

Choose your country and hours, then **Start work**. That's it.

Keep the `kairos` folder where it is, because your hours are saved in it. If you move it, run
`browser install` again. More about the extension, and how exactly hours are counted, is in the
[extension guide](extension/README.md).

Installers for people without Go, and how to build them: [installers/README.md](installers/README.md).

## Privacy

- **Your hours stay on your computer**, in one database file in the folder `.kairos`.
- **No account, no cloud, no tracking.** The extension talks only to the Kairos program on your computer.
- **A copy every day.** Kairos keeps the last 14 days and one copy for each of the last 12 months, and can
  save a second copy in a folder you choose.
- **AI is optional.** Nothing is sent to an AI until you ask it something, and with
  [Ollama](docs/ai.md) on your own computer it stays there too.

## Move to another computer

Open **Move data** on the dashboard and save everything in one file: hours, leave, holidays,
projects, settings and colors. Open the same page on the other computer and choose the file. It
works between Windows, Mac and Linux, shows you first what will change, and can be undone.

The file isn't encrypted, so keep it to yourself. Kairos excludes API key settings and the local MCP token. Keep secrets out of notes and other exported text.

Transfers support files up to 16 MiB, project names up to 100 characters and up to [10,000 assistant notes](docs/ai.md#saved-notes). Kairos checks the file and its settings before import. See [transfer limits and recovery](docs/commands.md#another-computer) and [where to keep your data](docs/commands.md#where-everything-is-saved).

## In the terminal

Everything you record in the browser is there too:

```bash
kairos clockin "New landing page" -p "Website redesign"
kairos status
kairos clockout

kairos week
kairos vacation 2027-02-01 --to 2027-02-05
kairos export md -s 2026-12-01 -e 2026-12-31 -o december.md
```

On Windows, write `.\kairos.exe` in the Kairos folder, and `./kairos` on Mac and Linux. All commands
and settings are in the [command reference](docs/commands.md).

## Ask about your hours

`kairos ask "Can I leave now?"` uses Ollama on your computer by default. Local Ollama still
works over HTTP. For Ollama on another machine, [set an HTTPS address](docs/ai.md#on-your-computer-with-ollama)
with `kairos setup --interactive`.

For OpenAI, Claude or Gemini, set `OPENAI_API_KEY`, `ANTHROPIC_API_KEY` or `GEMINI_API_KEY` for
the provider you choose. The environment takes priority over an optional Kairos entry in macOS
Keychain or Windows Credential Manager. Legacy YAML keys work only with the store disabled.
Run `kairos config` to see the source without printing the key or contacting a provider.
See [AI setup and key rotation](docs/ai.md#in-the-cloud).

**Using an assistant plan.** Sign in to your assistant separately, run `kairos mcp start` and
[configure the local bearer token](docs/ai.md#connect-an-assistant). Starting in 0.12.3, existing
clients also need the token. Your assistant can ask for your hours
through MCP. The `think` tool can also call your configured provider and incur API charges.

- [Claude Code](https://code.claude.com/docs/en/legal-and-compliance) handles its own login and plan.
- [OpenAI](https://developers.openai.com/siwc/quickstart) offers a registered sign-in flow for
  eligible clients. Kairos doesn't implement it.
- [Google Antigravity](https://antigravity.google/docs/faq) supports MCP through its own client.
  Direct Gemini requests from Kairos require an API key.

Kairos never reads another application's login files or reuses its tokens.

## Contributing

Bug reports and ideas are welcome as [issues](https://github.com/sriinnu/kairos/issues), and so are pull
requests. Before you send one, run the tests:

```bash
go test ./...
node --test extension/*.test.js
```

| Folder | What is in it |
|---|---|
| `cmd/kairos` | The commands |
| `internal` | Hours, leave, holidays, storage, backup, and the connection to the browser |
| `extension` | The popup and the dashboard, in plain HTML, CSS and JavaScript |
| `mac` | Setup and package for Mac |

Never test with the Kairos you track your real hours with. Use a copy of the program in an empty
folder that has an empty folder `.kairos` in it.

## The name

The ancient Greeks had two words for time. *Chronos* is the time that clocks count. *Kairos*
(καιρός) is the right moment, the one to start, to rest, or to go home.

## License

[MIT](LICENSE). Made by [Sriinnu](https://github.com/sriinnu).

Holiday dates come from [vacanza/holidays](https://github.com/vacanza/holidays)
([license](internal/holidays/LICENSE-data)), and PDF files are read with
[PDF.js](https://mozilla.github.io/pdf.js/) ([license](extension/vendor/LICENSE-pdfjs)).
