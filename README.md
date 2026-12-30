# Factbed CLI

Read, write and search your [Factbed](https://factbed.io) facts from the terminal, a script or a CI job.

## Install

```bash
npm install -g @factbed/cli          # or, without installing: npx @factbed/cli
brew install factbed/tap/factbed
```

Or download it from [Releases](https://github.com/factbed/cli/releases). It is one file, for macOS, Linux and Windows.

Then create an API key in the [dashboard](https://dashboard.factbed.io) and put it in the environment:

```bash
export FACTBED_KEY=fb_live_…
```

## Use

```bash
factbed docs                                  # the docs in your workspace
factbed docs customer.northwind               # the facts in one of them
factbed search renewal date                   # find facts by their words
factbed get customer.northwind#renewal_date   # read one
```

In a terminal, `get` also shows the version, the source and its date. In a script it prints only the value:

```bash
RENEWAL=$(factbed get customer.northwind#renewal_date)
```

To write a fact, say where it comes from. A new one needs a doc and a kind, which is `paragraph`, `list` or `date`:

```bash
factbed create-doc customer.northwind --title "Northwind" --description "What we agreed with Northwind."
factbed set customer.northwind#renewal_date 2027-03-01 --kind date --source "CRM note"
factbed set customer.northwind#contacts --item "Ana, sales" --item "Bo, legal" --source "CRM note"
```

To change one, give the version you read. If someone changed it since, nothing is saved and you see what it says now:

```bash
factbed set customer.northwind#renewal_date 2027-06-01 --if-version 1 --source "Contract" --dated 2026-12-01
```

To delete a fact that should never have been saved, such as someone's address, give its version too. All its versions go with it. You can restore it for 7 days, and then it is gone for good:

```bash
factbed delete customer.northwind#home_address --if-version 2
factbed restore-deleted customer.northwind#home_address
```

`factbed set --help` has the rest, and so does every other command.

## In scripts

Every command takes `--json`. The answer goes to standard output, and an error to standard error as JSON with a `code` and a `detail`.

The `code` is the API's, such as `not_found` or `version_conflict`. These come from the command itself:

| `code` | Meaning |
|---|---|
| `unreachable` | The API didn't answer, or its answer broke off. A change may have been saved all the same |
| `bad_answer` | The answer wasn't from the Factbed API, or this version can't read it |
| `interrupted` | It was stopped, with Ctrl-C or SIGTERM. A change may have been saved all the same |
| `input_failed` | The value couldn't be read from standard input |
| `output_failed` | The command ran, but its output couldn't be written |

A mistake in the command is `invalid_input`, and a missing key is `unauthorized`, as in the API.

| Exit code | Meaning |
|---|---|
| 0 | It worked. A search that finds nothing is 0 too |
| 1 | The network or the server failed, it is calling too fast, or the output couldn't be written |
| 2 | The command, or a value in it, can't be right |
| 3 | There is no such doc or fact, or the fact was retired |
| 4 | Nothing was saved or deleted, because of what is there: a fact at another version, a retired or deleted fact, or a doc with that name |
| 5 | There is no API key, or it doesn't work |

If the API says it is called too fast, the command waits as long as it asks, up to 30 seconds at a time, and tries again up to three times.

## Development

```bash
go test ./...
go run ./cmd/factbed help
```

`FACTBED_API_URL` replaces `https://api.factbed.io/v1`. `RELEASING.md` has how a version is released.
