"""Locate pinned legacy service paths without changing signed source identities."""

ORIGINS = {"individual-owner-service": "owner", "business-operations-service": "business"}


def checkout_path(reference):
    parts = reference.split("/", 2)
    if len(parts) == 3 and parts[0] == "services" and parts[1] in ORIGINS:
        return "archive/" + parts[1] + "/" + parts[2]
    return reference
