#!/bin/sh
# Writes the object tables again. The folder is one with the MIB files that
# NTCIP publishes ("NTCIP MIB Files/v2.2.07" and "2000").
set -e
cd "$(dirname "$0")/../.."
new="$1/v2.2.07" old="$1/2000" out=internal/mib/data
go run ./tools/mibgen -out $out/1203v1.tsv -title "NTCIP 1203:1997 and NTCIP 1201:1996" "$new/1203v1997.mib" "$old/1201GLO.mib"
go run ./tools/mibgen -out $out/1203v2.tsv -title "NTCIP 1203 v02 and NTCIP 1201 v02" "$new/1203v0239.mib" "$new/1201v0232.mib"
go run ./tools/mibgen -out $out/1203v3.tsv -title "NTCIP 1203 v03, NTCIP 1201 v03 and NTCIP 1103 v03" "$new/1203v0305.mib" "$new/1201v0307 Main.mib" "$new/1201v0307 AuxIO2.mib" "$new/1201v0307 AuxIO1.mib" "$new/1103v0352-Report.mib" "$new/1103v0352-Security.mib"
go run ./tools/mibgen -out $out/1204v1.tsv -title "NTCIP 1204:1998 with its amendment 1, and NTCIP 1201:1996" "$new/1204v0112.mib" "$old/1201GLO.mib"
go run ./tools/mibgen -out $out/1204v1first.tsv -title "NTCIP 1204:1998 before its amendment 1, and NTCIP 1201:1996" "$old/1204ESS.mib" "$old/1201GLO.mib"
