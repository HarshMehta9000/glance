# glance

> Reads your staged diff and tells you what's wrong before you commit, grounded in your real codebase instead of just the diff. One Go binary, no setup.

[![Go](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Single binary](https://img.shields.io/badge/deps-stdlib%20only-brightgreen.svg)](#why-go-and-no-framework)
[![Pre-commit](https://img.shields.io/badge/runs-pre--commit-blue.svg)](#use-it-as-a-pre-commit-hook)
[![Tests](https://img.shields.io/badge/tests-go%20test-informational.svg)](#run-the-tests)

---

## The short version

I got tired of pushing code, waiting five minutes for a bot to review it in CI, and then fixing stuff I could've caught before I ever hit commit. So I built glance. It's a little command I run right before `git commit`. It looks at what I've staged, checks it against the actual code in my repo, and prints a short list of real problems. If there's nothing worth saying, it stays quiet. If it finds something that'll break, it stops the commit.

The idea came from a much bigger multi-agent PR reviewer I'd been working with. I liked what it did but not where it lived (in CI, after the fact, behind a webhook). So I asked the obvious question: what's the simplest version of "turn a change into a useful opinion," and where do I actually want that opinion? The answer was my terminal, half a second before I commit. No server, no webhook, no waiting. Just glance.

That's the whole thing. Everything below is the detail.

---

## The one thing that makes it better

Most LLM reviewers are webhook bots. They see your diff after you push, and they only ever see the diff. That's a real blind spot: a bot like that can't tell you "you're calling `calculate_total()` with one argument but it takes two," because it doesn't have `utils.py`. It's not running on the machine that has your code.

glance does. Because it runs locally, it has the one thing those bots can't get at: your actual repo on disk. Before it asks the model anything, it finds the imports your diff touches, reads the real definitions off disk, and hands them over as ground truth. So a made-up internal call gets caught against the real code instead of guessed at.

It's not more agents. It's more grounding, for free, because the files are sitting right there.

## How it's put together

![glance architecture pipeline](docs/architecture.svg)

Five small files, one straight path. Read the staged diff, ground it against local code, ask the model once, filter down to what matters, and print, with an exit code that stops the commit if there's a blocker.

## How a finding gets to your terminal

![glance finding data flow](docs/dataflow.svg)

The model hands back everything it found. glance is picky about what you actually see. It drops anything low-confidence, because a maybe you have to go evaluate yourself defeats the point of the tool. And when there's a real blocker, it hides the nits, because nagging you about naming while something is actually broken is just noise.

## What it does

1. **Grounds findings in your local code.** It resolves the diff's imports, reads the real definitions, and checks your calls against them. This is the part that makes it different. (Grounding is Python-only for now. The reviewer still works on any language, it just doesn't pull local context for non-Python files yet.)
2. **Can only pick, never invent.** The model returns a structured list through forced tool-use, so it physically can't free-type a review. Every finding is tied to a real line and carries its own confidence score.
3. **Stays quiet on purpose.** The confidence gate and the blocker-aware nit suppression from the two diagrams above are what keep the output to signal only.
4. **Reads your staged diff by default.** No flags needed; it runs `git diff --cached`. Hand it a saved diff file and it'll review that instead.
5. **`--explain` shows its work.** Each finding comes with the evidence behind it, like "`calculate_total()` takes 2 args per `utils.py:1`," so you can check it instead of just trusting it.

## Install on macOS or Linux

```bash
git clone https://github.com/HarshMehta9000/glance.git
cd glance
go build -o glance .
sudo mv glance /usr/local/bin/    # or any folder on your PATH
```

One binary. No runtime, no `pip install`, no venv.

## Install and run on Windows

Same idea, Windows flavour. You'll need [Go for Windows](https://go.dev/dl/) and Git installed.

In PowerShell:

```powershell
git clone https://github.com/HarshMehta9000/glance.git
cd glance
go build -o glance.exe .

# set your key for this session
$env:ANTHROPIC_API_KEY = "sk-ant-..."

# stage something, then:
git add .
.\glance.exe
.\glance.exe --explain
```

To run it as plain `glance` from anywhere, move `glance.exe` into a folder that's on your PATH. The easy way: make a folder like `C:\tools`, drop the exe in it, then add `C:\tools` under System Properties, Environment Variables, Path.

If you don't want to set your key every session, set it permanently:

```powershell
setx ANTHROPIC_API_KEY "sk-ant-..."
```

(Open a fresh terminal after `setx` for it to take.)

The pre-commit hook works on Windows too, as long as `glance` is on your PATH and you commit from Git Bash or a similar shell. Git runs the hook through its own bundled `sh`.

## Using it

```bash
export ANTHROPIC_API_KEY=sk-ant-...

git add .
glance                        # review staged changes
glance --explain              # ...and show the evidence behind each finding
glance testdata/sample.diff   # review a saved diff instead
```

### Use it as a pre-commit hook

```bash
cp hooks/pre-commit .git/hooks/pre-commit
chmod +x .git/hooks/pre-commit
```

Now every `git commit` runs glance first. A blocker stops the commit. If you know better, `git commit --no-verify` skips it.

### What the exit codes mean

This is the actual contract that lets glance work as a hook:

| code | meaning | commit |
|------|---------|--------|
| `0`  | clean, or only concerns and nits | goes through |
| `1`  | at least one blocker | stopped |
| `2`  | glance itself failed (no key, not a git repo, network down) | goes through anyway |

That last row is deliberate. A tool that blocks your commit because it broke is infuriating, so glance fails open and gets out of your way.

## Configuration

The whole config surface, and that's on purpose:

| env var | what it does | default |
|---------|------|---------|
| `ANTHROPIC_API_KEY` | required | none |
| `GLANCE_MODEL` | which model to use | `claude-haiku-4-5-20251001` |

The confidence floor (`0.6`) is a constant in `render.go`. Edit it there if you want glance louder or quieter.

## Why Go, and no framework

A local pre-commit tool lives or dies on friction. Go gives you a single static binary: drop it on your PATH and it just runs. No interpreter, no resolving dependencies at commit time, instant startup every single time. The one network call (Anthropic's `/v1/messages`) is about 40 lines of `net/http`, so pulling in a whole SDK to hide it would trade away the single-binary win for nothing. Stdlib only, on purpose.

## What's in the repo

| file | what it's for |
|------|------|
| `main.go` | wiring, flags, exit codes |
| `git.go` | reads the staged diff |
| `ground.go` | resolves imports and reads the real local files (the differentiator) |
| `llm.go` | the one tool-use call |
| `render.go` | confidence gate, nit suppression, colored output |
| `types.go` | shared types and config |
| `filter_test.go` | tests for the filtering rules |

## Run the tests

Pure logic, no network, runs in milliseconds:

```bash
go test ./...
```

<!-- =================================================================== -->
<!-- LIVE DEMO GOES HERE, built next.                                    -->
<!--   demo/ : a small clickable page that walks a review on the sample  -->
<!--           diff (no API key needed), so the README links to          -->
<!--           something you can actually try.                           -->
<!-- =================================================================== -->

## Try the local demo

Run `go run . --demo-server` and open `http://127.0.0.1:5192/demo/` for a clickable walkthrough backed by the Go binary. It uses the richer checkout bug from `testdata/complex.diff`, so it does not need an API key or a staged commit.

![glance demo overview](docs/demo-overview.png)

The demo shows the commit gate, animated review steps, editable diff input, changed/unchanged filters, kept findings, raw candidates, terminal output, and local grounding evidence.

![glance demo diff and grounding panels](docs/demo-detail.png)

## License

MIT, 2026 [Harsh Mehta](https://github.com/HarshMehta9000)
