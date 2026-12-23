# AI and assistants

Kairos works completely without AI. If you want it, there are two ways:

- **[Ask Kairos](#ask-kairos)** a question in the terminal, and a language model answers with your hours.
- **[Connect an assistant](#connect-an-assistant)**, such as Claude Code, so that it can read your hours itself.

## Ask Kairos

```bash
kairos ask "Can I leave now?"
kairos ask "How many hours are left this week?"
kairos predict     # will I reach my hours this week?
kairos analyze     # my work patterns
```

| Provider | Runs | |
|---|---|---|
| [Ollama](https://ollama.com) | On your computer | The default |
| OpenAI | In the cloud | Needs an API key |
| Gemini | In the cloud | Needs an API key |
| Claude | In the cloud | Doesn't work yet, because Kairos turns down valid keys |

### On your computer, with Ollama

Install [Ollama](https://ollama.com/download), then:

```bash
ollama pull llama3.2
kairos ask "Can I leave now?"
```

For another model or address, run `kairos setup --interactive`.

### In the cloud

Choose the provider:

```bash
kairos setup --provider openai
```

Then add your key to `.kairos/config.yaml`, with a model that your account can use:

```yaml
openai_api_key: your-key
openai_model: gpt-4
```

For Gemini these are `gemini_api_key` and `gemini_model`. The built-in model names are old, so
choose a current one. Keys are only read from this file, not from environment variables, and are saved as
plain text. Git leaves the file out, and an export for another computer doesn't contain them.

**What is sent.** Only when you run `ask`, `predict` or `analyze`, and only to the provider you chose: your
question, your hours for each day of this week, today and the month, when you started, your plan, the hours of
leave, and with `analyze` the totals of the last three archived months.
Notes, projects and the kind of leave are not sent.

## Connect an assistant

Kairos has a server for the [Model Context Protocol](https://modelcontextprotocol.io) (MCP).

```bash
kairos mcp start             # keep it running, on port 8765 unless you add -p 9000
```

In Claude Code:

```bash
claude mcp add --transport http kairos http://localhost:8765/mcp
```

For other assistants, `kairos mcp register` prints the configuration.

Only programs on this computer can reach the server, because it has no login. What an assistant reads from it
goes wherever that assistant runs.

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
kairos mcp query persist action=list
```
