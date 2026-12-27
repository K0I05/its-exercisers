# Reading the report

The report is an Excel workbook with six sheets. The pictures here are from tests of the simulated devices in [its-simulators](https://github.com/K0I05/its-simulators), not of real ones.

A report is test evidence. It is not a certification, and passing does not prove that a device meets every part of the standard. Each report says so at the top.

## Summary

![The Summary sheet: what was tested and when, how many requirements passed or failed, facts about the sign, and what failed](images/report-summary.png)

Start here. A red line under the title is something you should know, such as a message that could not be put back exactly. *What failed* at the bottom links to each failed requirement.

## Results

![The Results sheet, with a failed line at the top because the sign is 125 pixels wide and 144 were expected](images/report-results.png)

One line for each requirement. Lines that begin with *Yours* are values you gave with `-expect`.

- **Needed** says whether the standard makes it mandatory, or you did.
- **Why** says what was done and seen.
- **Exchange** links to the request behind it.
- For signs, the last column has the standard's own test cases for the same thing.

## Values

![The Values sheet: each object that was read, its value, and what the standard allows](images/report-values.png)

What was read for each requirement. *Problem* is filled in where a value is not allowed, or not what you expected.

## Objects

![The Objects sheet: every object of the standard, whether it is present, how many rows it has, and an example](images/report-objects.png)

Every object of the standard, and whether the device has it. Use it to compare two devices, or a device with its documentation.

## Exchanges

![The Exchanges sheet: each request with its time, what was sent, the answer, and how long it took](images/report-exchanges.png)

Every request with its answer, in order. This is what to send to a manufacturer with a question, because it can be repeated.

## About

How to read the report, what the program cannot tell, and the sources. Look at the report before you share it: passwords are left out, but addresses and the texts on the sign are in it.

## A weather station

![The Summary sheet of a weather station test, in which nothing failed](images/report-ess-summary.png)

The sheets are the same. See [what is tested at a weather station](weather-stations.md).
