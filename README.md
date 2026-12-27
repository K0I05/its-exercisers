# its-exercisers

Tests traffic devices against their NTCIP standard and writes the outcome to an Excel workbook: pass, fail or not supported for every requirement, with the values that were exchanged.

| Device | Standard | Versions | |
|---|---|---|---|
| Dynamic message sign | NTCIP 1203 | 1, 2 and 3 | [What is tested](docs/message-signs.md) |
| Road weather station (environmental sensor station) | NTCIP 1204 | 1 | [What is tested](docs/weather-stations.md) |

A report is test evidence. It is not a certification, and passing does not prove that a device meets every part of the standard. The program has been tried on simulated devices only, not on a real one yet.

![The first sheet of a report about a message sign: the test, the results counted by kind, the sign, and one failed requirement](docs/images/report-summary.png)

## Features

- **One program, two ways to use it:** a form in the browser, or the command line for scripts and scheduled tests.
- **Safe to start with:** it only reads until you say otherwise, and then it puts back what it changed.
- **A result for every requirement,** with the reason in plain words and a link to the exchange that shows it.
- **Your specification too:** compare the device with values you expect, and make options mandatory.
- **Strict:** it checks value ranges, checksums, error codes and refusals, and not only whether an object answers.
- **All the evidence:** each request and answer with its time, and every object of the standard with whether the device has it.
- **Made for slow lines:** longer waits, pauses between requests, and a quick test that skips the full walk.

## Start

You need [Go](https://go.dev/dl/) 1.26 or later to build it.

```sh
go build ./cmd/exerciser
./exerciser                                             # opens a form in the browser
./exerciser -address 10.0.0.5 -version 2                # tests a sign and writes a report
./exerciser -device ess -address 10.0.0.6 -version 1    # tests a weather station
```

On Windows the program is `exerciser.exe`. The form runs at http://localhost:8300 and can only be opened on the same computer, because it can command devices.

### The form

Choose the device and the version of its standard, give its address, and start. The page says what the test is doing, and shows the result with the report to download.

| Before | After |
|---|---|
| ![The form asks for the device, version, address, community name and how far the test goes](docs/images/form.png) | ![The result: 57 passed, 1 failed because the sign is 125 and not 144 pixels wide](docs/images/form-result.png) |

### The command line

```
$ exerciser -address 127.0.0.1:1161 -version 1 -expect spec.txt -o report.xlsx
...
Pass            28
Fail            1
Not supported   1
Not tested      35
Not applicable  0

Failed: Yours 1 vmsSignWidthPixels is 144
  The sign gives 125.

Report: report.xlsx
```

The exit code is 0 when nothing failed, 1 when something did, and 2 when the test could not run. Many results are "Not tested" here because the test only read.

### Try it without a device

[its-simulators](https://github.com/K0I05/its-simulators) has a [message sign](https://github.com/K0I05/its-simulators/tree/main/cmd/smsign) and a [weather station](https://github.com/K0I05/its-simulators/tree/main/cmd/smess) to test. Start one, then:

```sh
./exerciser -address 127.0.0.1:1161 -version 1 -display              # smsign
./exerciser -device ess -address 127.0.0.1:11204 -version 1 -write   # smess
```

## How far a test goes

A test only reads unless you say otherwise.

| | Command line | What happens at a sign |
|---|---|---|
| Only read | (always) | Nothing is changed. |
| Store | `-write` | Test messages, a font, a graphic and a schedule are stored in places that are empty, settings are changed for a moment, and everything is put back. What the sign shows stays the same. |
| Display | `-display` | The sign also goes blank, shows TEST, changes its brightness and runs its pixel test for a few minutes, then gets its own message back. **Do not use this on a sign that drivers can see.** |

At a weather station `-write` changes some settings for a moment, and there is no display level. The pages about [message signs](docs/message-signs.md) and [weather stations](docs/weather-stations.md) say exactly what is changed, and what the program never does.

Stopping the test, with Ctrl+C or the button in the form, also puts everything back. What cannot be put back is named at the top of the report. If the program itself is killed, or the connection is lost, nothing can be put back: the message TEST ends by itself after 5 minutes at most.

## The report

![The Results sheet: one line for each requirement, with its result in color, the reason, the exchange and the standard's own test cases](docs/images/report-results.png)

| Result | Meaning |
|---|---|
| Pass | Everything the program could check about it is right. |
| Fail | Something the standard asks for is missing or wrong. |
| Not supported | The device does not offer it, and the standard allows that. |
| Not tested | It needs a test that was not switched on, a person at the device, or a sensor that gives readings. |
| Not applicable | It is about another kind of device. |

[Reading the report](docs/report.md) goes through each sheet. Community names are passwords and are left out of the report. Messages and addresses are in it.

## Your own demands

The standard leaves much to the specification of a project. Two options bring that in. In the form they are under *More settings*.

`-expect file` compares the device with values you give, one per line, with `=`, `>=` or `<=`:

```
# from the specification
vmsSignWidthPixels = 128
numFonts >= 4
dmsSignType = vmsFull
```

`-require fonts,graphics,3.5.2.2` makes options mandatory, by requirement number or by name. The names are listed for [message signs](docs/message-signs.md#options-you-can-require) and [weather stations](docs/weather-stations.md#options-you-can-require).

## All options

| Option | What it does |
|---|---|
| `-address` | Address of the device, with :port when it is not 161 |
| `-admin-community` | Administrator's community name, only to read the access settings |
| `-community` | SNMP community name for reading (default "public") |
| `-device` | Kind of device: dms (message sign) or ess (weather station) (default "dms") |
| `-display` | Also show test messages on the sign; includes -write |
| `-expect` | File with expected values, one per line, such as: vmsSignWidthPixels = 128 |
| `-o` | Name of the report file |
| `-open` | Open the form in the browser (default true) |
| `-pause` | Rest between requests, for slow connections |
| `-quick` | Do not walk through every object |
| `-require` | Options this device must have: requirement numbers or names, separated by commas |
| `-slot` | Message number to test with; it has to be empty (default: the last empty one) |
| `-timeout` | How long to wait for an answer (default 3s) |
| `-version` | Version of the standard: 1, 2 or 3; weather stations only 1 |
| `-walk-limit` | Objects to read at most in that walk (default 20000) |
| `-web` | Address of the form, when there is no -address (default "localhost:8300") |
| `-write` | Also store test messages and settings, and put everything back; the face of a sign stays as it is |
| `-write-community` | Community name for writing, when it is another one |

## What it cannot tell

- It sees what the device says, not what it does. Whether the right pixels light up, or a fault is noticed, needs a person. Whether a weather station measures right needs a reference instrument beside it.
- Weather stations of version 2 and later are not covered. A station that looks like one gets a warning.
- It speaks SNMPv1 over UDP, not STMP, serial lines or SNMPv3.
- Whether a sign offers enough of the choices in the standard, such as ways to color text, is for your specification to say.

## Inside

| | |
|---|---|
| `internal/snmp` | A strict SNMP client that records every exchange |
| `internal/mib` | The objects of each version, with their allowed values |
| `internal/exercise` | Running tests, putting things back, and collecting results |
| `internal/dms` | The requirements for message signs and their tests |
| `internal/ess` | The same for weather stations |
| `internal/report` | The workbook |
| `internal/web` | The form |
| `tools/mibgen` | Makes the object tables from the published MIB files |

`go test ./...` runs the program against a small sign written for the tests: a correct one for each version, which has to pass and be left as it was, and 30 broken ones, each of which has to fail the requirement it breaks. The weather station tests do the same with 47 broken stations. This repository shares no code with any simulator, so that a mistake in one is not repeated in the other.

A new kind of device gets a package beside `internal/dms`, a line in `internal/settings` and one in the form.

## Sources

The requirement tables are based on NTCIP 1203 PRL or RTM, and the tests on NTCIP 1203 TRF. Used by permission. Original text © AASHTO / ITE / NEMA. The logical flow of the test procedures was changed: steps were combined, reordered, left out and added. Version 1 of NTCIP 1204 has conformance groups and no test procedures; the tests for weather stations were written for this program. The object tables are derived from NTCIP 1201, NTCIP 1203 and NTCIP 1204. Used by permission of AASHTO / ITE / NEMA. The standards themselves are at [ntcip.org](https://www.ntcip.org).

The program is under the Apache License 2.0.
