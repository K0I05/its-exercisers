# Message signs: what is tested

Dynamic message signs are tested against NTCIP 1203 version 1 (1997), 2 or 3. Give the version that the sign's documentation names.

```sh
exerciser -address 10.0.0.5 -version 2                  # only read
exerciser -address 10.0.0.5 -version 2 -write           # also store, and put everything back
exerciser -address 10.0.0.5 -version 2 -display         # also show test messages
```

## What it looks at

| Subject | Only read | With `-write` | With `-display` |
|---|---|---|---|
| The sign | type, size, pixels, spacing, technology, beacons | | |
| Fonts | every character, bitmap sizes, version numbers | in version 2 and 3: store and delete one, when there is an empty place | |
| Graphics (2 and 3) | list, sizes and types | store, read back and delete one | |
| Messages | the stored ones, the space left, their checksums | store and delete; refuse wrong markup and wrong steps | |
| MULTI markup | | each tag: pages, lines, colors, flashing, moving text, fields and more | |
| Showing messages | the message on the sign and where it came from | | show, blank, priorities, durations; refuse a wrong activation |
| Fallback messages | after a power loss, a reset, silence, the end of a message | change and put back | |
| Brightness | levels and light sensor | | set by hand |
| Schedule and clock | read | store a schedule entry; set the clock to the time it has | |
| Health | error status, pixels, lamps, fans, power, temperatures, doors | | the sign's own pixel test |
| SNMP | any order and grouping of objects, the full walk, answer times | | |

Version 1 has no numbered requirements, so its report follows the conformance groups. In versions 2 and 3 the numbers are those of the standard, with the numbers of its own test cases beside them.

## What each level does to the sign

- **Only read:** nothing is changed.
- **`-write`:** test messages, a font, a graphic and a schedule go into places that are empty, and settings are changed for a moment. Everything is put back. What the sign shows stays the same.
- **`-display`:** the sign also goes blank, shows TEST, changes its brightness and runs its pixel test for a few minutes. Then it gets its own message back. **Do not use this on a sign that drivers can see.**

## What it never does

It never resets a sign, deletes messages that are not its own, clears the event log, changes passwords, takes control from someone at the sign or switches ports for other equipment. The report marks those requirements as not tested and says why.

## Options you can require

These names work with `-require`, beside requirement numbers such as `3.5.2.2`:

| Name | |
|---|---|
| `fonts`, `graphics`, `fields` | fonts, graphics, fields in messages such as the time |
| `schedule`, `log` | the schedule and the event log |
| `autobright`, `lightdetails` | automatic brightness, details of the light sensors |
| `climate`, `environment`, `humidity`, `ambient` | fans and heaters, temperatures in the sign, humidity, outside temperature |
| `door`, `details`, `fuel` | door status, details of the power supplies, fuel level |
| `auxio`, `speedlimit` | ports for other equipment, the speed limit |
