# AI and assistants

Time tracking works without AI, a subscription or an API key.

| How you want to ask about your hours | What you need |
|---|---|
| In your own [assistant](#connect-an-assistant) | A signed-in assistant that supports MCP. Ask it to read your hours and answer directly. |
| In the terminal with a [local model](#on-your-computer-with-ollama) | Ollama and a downloaded model. No cloud key is needed. |
| In the terminal with a [cloud model](#in-the-cloud) | An API key for the provider you choose. API usage can cost extra. |

## Ask Kairos

```bash
kairos ask "Can I leave now?"
kairos ask "How many hours are left this week?"
kairos predict     # will I reach my hours this week?
kairos analyze     # my work patterns
```

| Provider | Runs | |
|---|---|---|
| [Ollama](https://ollama.com) | On your computer by default, or on an HTTPS server | No API key |
| OpenAI | In the cloud | Needs an API key |
| Gemini | In the cloud | Needs an API key |
| Claude | In the cloud | Needs an API key |

### On your computer, with Ollama

Install [Ollama](https://ollama.com/download), then:

```bash
ollama pull llama3.2
kairos ask "Can I leave now?"
```

For another model or address, run `kairos setup --interactive`. HTTP works on this computer
with `localhost`, `127.0.0.1` or `[::1]`. Every other server, including one on your home
network, needs HTTPS. A remote server receives your question and work details such as hours and goals.

If you saved a remote HTTP address in an earlier version, Kairos skips the connection.
Run `kairos setup --interactive`, choose `ollama` and enter the server’s HTTPS base address,
such as `https://models.example`. If the server only supports HTTP, configure HTTPS there
or use a local Ollama installation at `http://localhost:11434`. Time tracking works without AI.

Use an address without embedded credentials, a query or a fragment.
Kairos refuses redirects on both the connection check and the model request. If your server
redirects, configure the final trusted address directly, including the correct scheme and port.

### In the cloud

Choose the provider:

```bash
kairos setup --provider openai
```

Choose the model in `.kairos/config.yaml`; for example:

```yaml
openai_model: gpt-4
```

Choose a model your account can access. For Gemini, use the bare model ID, such as
`gemini-2.5-flash`, without a `models/` prefix, path, query or fragment. Set the key for the chosen
provider in the environment of the process that starts Kairos. Avoid putting the key in shell
history, command arguments or screenshots.

| Provider | Environment variable | Legacy YAML field |
|---|---|---|
| OpenAI | `OPENAI_API_KEY` | `openai_api_key` |
| Claude | `ANTHROPIC_API_KEY` | `claude_api_key` |
| Gemini | `GEMINI_API_KEY` | `gemini_api_key` |

Kairos checks the selected provider's environment variable first. Empty values and whitespace
don't count. With no override, it uses the native store if enabled, otherwise the legacy YAML
field. Kairos never saves environment or store keys to the file.

Run `kairos config` to see the provider, whether a key is set and its source. This checks local
configuration only. It doesn't verify the key with a provider. The store may prompt when you
check the configuration, select a provider or use AI. Tracking hours, updating the time zone,
starting MCP, exporting and using Ollama don't require a cloud credential lookup.

Before sending a question, Kairos checks model metadata. OpenAI and Claude must return a
nonempty list of model IDs, Gemini must identify the requested model, and Ollama must list
at least one named model. A list alone cannot confirm access to a particular model.

Cloud requests use HTTPS and send keys only in headers. OpenAI uses Bearer authorization,
Claude uses `x-api-key` and Gemini uses `x-goog-api-key`. Kairos refuses redirects. If a probe
fails, check the selected key for HTTP 401, account or model access for 403 and quota for 429.
Retry a timeout or server error later. Kairos omits upstream error bodies from diagnostics.

#### Native credential store (macOS and Windows)

Create an entry specifically for Kairos using the operating system's credential manager, then set
`credential_store: true` in the YAML file. This flag is local to this computer.

- macOS: in Keychain Access, create a generic password item named
  `com.sriinnu.kairos.api-key`, account `openai`, `claude`, or `gemini`, and the corresponding
  API key as its password. Kairos performs a targeted lookup for that service/account.
- Windows: in Credential Manager → Windows Credentials, add a Generic Credential with target
  `com.sriinnu.kairos.api-key/openai`, `com.sriinnu.kairos.api-key/claude`, or
  `com.sriinnu.kairos.api-key/gemini`. Enter the provider as the user name and the API key as the
  password. Use the GUI password field (UTF-16 text), not an arbitrary binary credential blob.

Kairos does not create, enumerate, migrate or delete keychain entries. An environment key still
wins; if the store flag is enabled but the entry is missing, locked or unreadable, Kairos does
not fall back to a possibly stale YAML key. On Linux and other systems leave the flag off and
use the environment or the legacy file. Restart the CLI or MCP server after changing credentials.
The browser may not inherit the environment of your terminal; the browser currently has no AI
key-entry feature. Never put API keys in the extension's storage.

On macOS and Linux, Kairos uses owner read/write mode (0600) on its configuration file and repairs
an existing file on read or save. Use a user-owned `.kairos` directory without group or public
write access. Kairos rejects linked config files, a symlinked config directory and ambiguous
credential fields. Use a single YAML mapping with plain credential fields and no merge keys.
Mode bits don't encrypt data or guarantee privacy under additional filesystem ACLs. On Windows,
Kairos checks the owner and access rules for configuration and MCP token files. If a file or
data folder grants other ordinary accounts access, move your data to a private folder before
retrying. Prefer Credential Manager. Remove a legacy plaintext key from the YAML after
confirming your new source is working. Do not copy the YAML to another computer or paste it into
a bug report. The portable export uses a separate settings schema and omits keys and the store flag.

If an older version may have exposed a key through config permissions, an error, a request URL,
or a diagnostic log, rotate that key with the provider. Changing permissions cannot undo past
exposure.

**What is sent.** The `ask`, `predict` and `analyze` commands and the MCP `think` tool can contact
the provider you chose. Depending on the request, that provider can receive your
question, your hours for each day of this week, today and the month, when you started, your plan, the hours of
leave, and with `analyze` the totals of the last three archived months.
Kairos uses the month from each archive filename and reads a single numeric total
from the first 4 KiB. It skips missing or invalid totals and excludes free-form
headings, notes, projects and leave names. The CLI shows control characters in
model answers as visible escape sequences.

## Connect an assistant

Kairos serves the [Model Context Protocol](https://modelcontextprotocol.io) (MCP) on this computer.
**Upgrading from 0.12.2 or earlier?** Stop the previous server. Replace its URL-only registration with the
authenticated entry below. Clients that cannot send a bearer header cannot use this HTTP server.

1. In a terminal, run `kairos mcp start` and leave it running. The first start creates a random token
   in `~/.kairos-mcp/token` for your OS account. Kairos reuses it across restarts. On macOS and Linux
   the directory is owner-only and the file mode is `0600`. Keep it out of Git, logs and screenshots.
2. In a second terminal, run `kairos mcp status` to check for the server’s authentication challenge.
   Then run `kairos mcp register`. It prints a JSON template containing a variable reference.
   For a different port, use the same `-p 9000` option on all three commands.
3. For [Claude Code](https://code.claude.com/docs/en/mcp#environment-variable-expansion-in-mcp-json),
   merge the `kairos` entry into the `mcpServers` object in your trusted project’s `.mcp.json`.
   A complete example for a new file follows.

```json
{
  "mcpServers": {
    "kairos": {
      "type": "http",
      "url": "http://127.0.0.1:8765/mcp",
      "headers": { "Authorization": "Bearer ${KAIROS_MCP_TOKEN}" }
    }
  }
}
```

Keep the numeric address `127.0.0.1` from `kairos mcp register`. A client using
`localhost` can choose IPv4 or IPv6. Kairos opens both loopback addresses before
serving, with IPv4 alone on systems without IPv6 loopback. If either address is in
use on that port, startup fails. Stop the other server or choose a free port, then
run `kairos mcp register` with that port and update your client URL.

Start the client from that project. In Bash or zsh, the following command supplies the token to
that client without putting its value in your command history.

```bash
KAIROS_MCP_TOKEN="$(<"$HOME/.kairos-mcp/token")" claude
```

Other clients may use a different variable syntax. Configure their private bearer-token setting
with the same value and keep the URL on loopback. Grant access only to trusted clients and projects.
A client with the token can read your hours and use the tools below. Data it reads goes wherever
the client runs. Sign in to your assistant separately. Kairos does not read its login credentials.

If you see HTTP 401, check the header, variable expansion and port, then restart the client.
To rotate a lost or exposed token, stop the server with Ctrl+C, remove only `~/.kairos-mcp/token`,
restart the server, and relaunch your clients with the new token. Moving your hours to a different
computer leaves this token behind.

The MCP `think` tool can make a separate API request using the provider selected in Kairos.
This may incur charges even when your assistant has a paid plan. Other MCP tools work without
provider credentials. With no available provider, `think` returns a local fallback.

| Tool | What the assistant gets |
|---|---|
| `consciousness` | Whether you are working, and the hours of today and the week |
| `think` | An answer to a question about your hours, from the provider above if there is one |
| `evolve` | The hours of the week and month, with general suggestions |
| `persist` | A place to store and find notes for later |

The assistant can't start or end work, or change entries. You can try a tool without an assistant:

```bash
kairos mcp query consciousness aspect=current
kairos mcp query persist action=store key=reminder value="Report is due on Friday"
kairos mcp query persist action=list limit=25
kairos mcp query persist action=search query=report limit=25 offset=0
```

### Saved notes

Kairos keeps up to 10,000 assistant notes and 32 MiB of note data per database.
That counts the UTF-8 bytes in keys, values, categories and encoded tags. Your
hours and the space SQLite uses to store records don't count toward that limit.

- A value can use 16 KiB. Keys, categories and search queries each allow 256 bytes.
- The MCP tool accepts up to 32 text tags of 128 bytes each. The JSON array
  must fit in 2 KiB.
- List and search examine up to 100 notes at a time, newest update first.
  Use `limit` from 1 to 100 and an optional `category`. Each result page fits
  in 128 KiB of JSON. Pass `next_offset` as `offset` with the same filters
  until that field disappears, even after an empty search page. If you edit
  the notes while paging, restart at zero because the order can change.

Kairos never automatically deletes notes to make room. If you reach a limit,
[back up your data](commands.md#where-everything-is-saved), then shorten or
remove notes by key. An older note too large for a page appears with
`omitted: true`. Use `kairos mcp query persist action=retrieve key=reminder`
with its key to read it. Transfers also need to fit the [file limits](commands.md#another-computer).

The HTTP server accepts four concurrent requests and up to 60 requests per
second across clients sharing its token. Wait a second after HTTP 429. For
tool results above 32 KiB, read the JSON in `content` instead of looking for
a second copy in `structuredContent`.
