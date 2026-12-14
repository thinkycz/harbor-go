import datetime
import re
import ssl


def rotation(record, now):
    proof = record.get("scheduled") or {}
    try:
        start, end = proof["dates"]
        at = datetime.datetime.fromisoformat(proof["at"])
        return bool(not record["failure"] and at.tzinfo and record["verified"] == proof["at"]
                    and re.fullmatch("[0-9a-f]{32}", proof["invocation"])
                    and proof["reload"] is True and proof["served"] is True
                    and proof["previous"] != proof["replacement"] == record["fingerprint"]
                    and all(re.fullmatch("[0-9a-f]{64}", proof[k]) for k in ("previous","replacement"))
                    and start.startswith("notBefore=") and end.startswith("notAfter=")
                    and ssl.cert_time_to_seconds(start.split("=",1)[1]) <= at.timestamp()
                    <= now < ssl.cert_time_to_seconds(end.split("=",1)[1]))
    except (KeyError, TypeError, ValueError, OverflowError):
        return False


def lineage_proven(records, now):
    if not records or not all(rotation(r, now) for r in records):
        return False
    return all(len({r['scheduled'][field] for r in records}) == 1
               for field in ('invocation', 'previous', 'replacement'))
