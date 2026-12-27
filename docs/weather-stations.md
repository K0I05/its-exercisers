# Weather stations: what is tested

Road weather stations (environmental sensor stations) are tested against NTCIP 1204 version 1 (1998), the version that most stations in the field still speak. Later versions are not covered; a station that looks like one gets a warning.

```sh
exerciser -device ess -address 10.0.0.6 -version 1            # only read
exerciser -device ess -address 10.0.0.6 -version 1 -write     # also change settings, and put them back
```

![The form for a weather station, with two levels: only read, and also change settings for a moment](images/form-ess.png)

## What it looks at

![The Results sheet for a weather station, with reasons such as: the air is -4.0 °C and the dew point -5.1 °C, with the wet bulb at -4.4 °C](images/report-ess-results.png)

| Subject | |
|---|---|
| Station | configuration, location, description, clock. These are mandatory. |
| Air | pressure, wind and gusts, temperature, humidity, dew point, visibility, sunshine, air quality |
| Rain and snow | whether and what falls, rate, start and end, totals, depths |
| Road | pavement and sub-surface sensors: temperature, state, freezing point, salt, moisture, faults |
| Other | mobile platforms, pavement treatment, staffed stations, schedule, event log |
| SNMP | any order and grouping of objects, the full walk, refusal of wrong values |

- The report follows the conformance groups of NTCIP 1204:1998. Configuration, location and the clock are mandatory; the others are options.
- A station that has only part of an optional group counts as not supporting it, with a list of what is missing. The standard lets a station have single objects without the whole group. A table that has rows and lacks one of its mandatory columns is a failure.
- An amendment of 1998 gave the category, description and location other object identifiers. The program finds out which of the two a station uses, tests it against those, and warns when they are the old ones.
- The standard has a value for "no reading" in most objects, such as 1001 for a temperature. A group that gives nothing else is marked as not tested.
- Readings are compared with each other: the average wind with the gust, the dew point with the temperature and humidity, the rain totals with each other, a pavement sensor's error with its temperature, and so on. A contradiction only fails when it is still there two seconds later.

Whether a station measures right needs a reference instrument beside it. The program only finds readings that are not allowed or that contradict each other.

## What `-write` does to the station

It changes the description, the clock and the settings of the pavement and sub-surface sensors, one at a time, and puts each back right away. The clock is set to the time it already had. It also sends two requests that the station has to refuse. There is no display level for a station.

It never spreads anything on the road and never starts a database transaction. The report marks those requirements as not tested and says why.

## Options you can require

These names work with `-require`, and so does a section number such as `4.2.4`:

`pressure`, `wind`, `spotwind`, `temperature`, `humidity`, `precipitation`, `preciprate`, `preciptotals`, `snow`, `radiation`, `visibility`, `pavement`, `pavementplus`, `subsurface`, `subsurfaceplus`, `mobile`, `treatment`, `airquality`, `staffed`, `schedule` and `log`.
