# its-exercisers

Tests traffic devices against their NTCIP standard and writes the outcome to an Excel workbook: pass, fail or not supported for every requirement, with the values that were exchanged.

| Device | Standard | Versions |
|---|---|---|
| Dynamic message sign | NTCIP 1203 | 1, 2 and 3 |
| Road weather station (environmental sensor station) | NTCIP 1204 | 1 |

A report is test evidence. It is not a certification, and passing does not prove that a device meets every part of the standard. The program has been tried on simulated devices only, not on a real one yet.

## Start

You need [Go](https://go.dev/dl/) 1.26 or later to build it.

```sh
go build ./cmd/exerciser
./exerciser                                             # opens a form in the browser
./exerciser -address 10.0.0.5 -version 2                # tests a sign and writes a report
./exerciser -device ess -address 10.0.0.6 -version 1    # tests a weather station
```

On Windows the program is `exerciser.exe`. The form runs at http://localhost:8300 and can only be opened on the same computer, because it can command devices.

`exerciser -help` lists every option. The exit code is 0 when nothing failed, 1 when something did, and 2 when the test could not run.

## How far a test goes

A test only reads unless you say otherwise.

| | Command line | What happens at a sign |
|---|---|---|
| Only read | (always) | Nothing is changed. |
| Store | `-write` | Test messages, a font, a graphic and a schedule are stored in places that are empty, settings are changed for a moment, and everything is put back. What the sign shows stays the same. |
| Display | `-display` | The sign also goes blank, shows TEST, changes its brightness and runs its pixel test for a few minutes, then gets its own message back. **Do not use this on a sign that drivers can see.** |

At a weather station `-write` changes the description, the clock and the settings of the pavement and sub-surface sensors, one at a time, and puts each back right away. It also sends two requests that the station has to refuse. The clock is set to the time it already had. There is no display level for a station.

Stopping the test, with Ctrl+C or the button in the form, also puts everything back. What cannot be put back is named at the top of the report. If the program itself is killed, or the connection is lost, nothing can be put back: the message TEST ends by itself after 5 minutes at most.

The program never resets a sign, deletes messages that are not its own, clears the event log, changes passwords, takes control from someone at the sign or switches ports for other equipment. At a weather station it never spreads anything on the road and never starts a database transaction. The report marks those requirements as not tested and says why.

## Reading the report

| Result | Meaning |
|---|---|
| Pass | Everything the program could check about it is right. |
| Fail | Something the standard asks for is missing or wrong. |
| Not supported | The device does not offer it, and the standard allows that. |
| Not tested | It needs a test that was not switched on, a person at the device, or a sensor that gives readings. |
| Not applicable | It is about another kind of device. |

The sheets are Summary, Results (one line for each requirement), Values (what was read for each), Objects (every object of the standard, and whether the device has it), Exchanges (every request with its answer) and About.

Requirement numbers are those of the standard, with the numbers of its own test cases beside them. Version 1 has no numbered requirements, so its report follows the conformance groups.

### Weather stations

- The report follows the conformance groups of NTCIP 1204:1998. Configuration, location and the clock are mandatory; the others are options.
- A station that has only part of an optional group counts as not supporting it, with a list of what is missing. The standard lets a station have single objects without the whole group. A table that has rows and lacks one of its mandatory columns is a failure.
- An amendment of 1998 gave the category, description and location other object identifiers. The program finds out which of the two a station uses, tests it against those, and warns when they are the old ones.
- The standard has a value for "no reading" in most objects, such as 1001 for a temperature. A group that gives nothing else is marked as not tested.
- Readings are compared with each other: the average wind with the gust, the dew point with the temperature and humidity, the rain totals with each other, a pavement sensor's error with its temperature, and so on. A contradiction only fails when it is still there two seconds later.

Community names are passwords and are left out of the report. Messages and addresses are in it.

## Your own demands

The standard leaves much to the specification of a project. Two options bring that in.

`-expect file` compares the device with values you give, one per line:

```
# from the specification
vmsSignWidthPixels = 128
numFonts >= 4
dmsSignType = vmsFull
```

`-require fonts,graphics,3.5.2.2` makes options mandatory, by requirement number or by name. The names are `ambient`, `autobright`, `auxio`, `climate`, `details`, `door`, `environment`, `fields`, `fonts`, `fuel`, `graphics`, `humidity`, `lightdetails`, `log`, `schedule` and `speedlimit`.

For weather stations they are `pressure`, `wind`, `spotwind`, `temperature`, `humidity`, `precipitation`, `preciprate`, `preciptotals`, `snow`, `radiation`, `visibility`, `pavement`, `pavementplus`, `subsurface`, `subsurfaceplus`, `mobile`, `treatment`, `airquality`, `staffed`, `schedule` and `log`. A section number such as `4.2.4` works too.

## What it cannot tell

- It sees what the sign says, not what the sign does. Whether the right pixels light up, or a fault is noticed, needs a person.
- Whether a weather station measures right needs a reference instrument beside it. The program only finds readings that are not allowed or that contradict each other.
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
