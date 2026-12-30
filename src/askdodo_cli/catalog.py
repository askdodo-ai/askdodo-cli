"""Anonymous, fixed-origin public catalog reads and explicit snapshots."""

import json
from decimal import Decimal
from datetime import datetime, timezone
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import ProxyHandler, Request, build_opener, HTTPRedirectHandler

BASE_URL = "https://gateway.askdodo.com/v1/api-models"
MAX_BYTES = 16 * 1024 * 1024


class CatalogError(Exception):
    """A catalog could not be safely read or interpreted."""


class _NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise CatalogError("Catalog redirects are not accepted")


def _loads(raw):
    def reject_constant(value):
        raise CatalogError("Catalog contains a non-finite JSON number")
    try:
        return json.loads(raw, parse_float=Decimal, parse_constant=reject_constant)
    except (ValueError, UnicodeError) as exc:
        raise CatalogError("Catalog is not valid JSON") from exc


def _rows(document):
    if isinstance(document, dict) and isinstance(document.get("catalog"), dict):
        return _rows(document["catalog"])
    if isinstance(document, list):
        rows = document
    elif isinstance(document, dict) and isinstance(document.get("data"), list):
        rows = document["data"]
    elif isinstance(document, dict) and isinstance(document.get("selected"), list):
        rows = []
        for item in document["selected"]:
            if isinstance(item, dict) and "matched" in item:
                if not isinstance(item["matched"], list):
                    raise CatalogError("Snapshot matched field must be a list")
                rows.extend(item["matched"])
            else:
                rows.append(item)
    else:
        raise CatalogError("Catalog must contain a data list")
    if not all(isinstance(row, dict) and isinstance(row.get("id"), str) and row["id"] for row in rows):
        raise CatalogError("Every catalog row must have a nonempty string id")
    return rows


def _timestamp(value):
    if not isinstance(value, str) or not value.strip():
        raise CatalogError("Offline snapshots require their original fetched_at timestamp")
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
        if parsed.tzinfo is None:
            raise ValueError("timezone required")
    except ValueError as exc:
        raise CatalogError("Snapshot timestamp must be ISO 8601 with a timezone") from exc
    return value


def load_catalog(model_type, catalog_file=None, source=None, fetched_at=None):
    """Return (rows, metadata); never fall back to an offline price implicitly."""
    if catalog_file:
        try:
            with Path(catalog_file).open("rb") as stream:
                raw = stream.read(MAX_BYTES + 1)
        except OSError as exc:
            raise CatalogError("Cannot read the explicitly selected snapshot: " + str(exc)) from exc
        if len(raw) > MAX_BYTES:
            raise CatalogError("Snapshot exceeds the 16 MiB limit")
        document = _loads(raw)
        metadata = document if isinstance(document, dict) else {}
        original_source = metadata.get("source")
        original_time = metadata.get("fetched_at") or metadata.get("observed_utc") or metadata.get("fetched_utc")
        if source and original_source and source != original_source:
            raise ValueError("--catalog-source cannot override the snapshot's original source")
        if fetched_at and original_time and fetched_at != original_time:
            raise ValueError("--catalog-fetched-at cannot override the snapshot's original timestamp")
        original_source = original_source or source
        if not isinstance(original_source, str) or not original_source.strip():
            raise CatalogError("Offline snapshots require source metadata or --catalog-source")
        timestamp = _timestamp(original_time or fetched_at)
        # The snapshot is explicit: it may intentionally contain only selected rows.
        rows = _rows(document)
        return rows, {"source": original_source, "fetched_at": timestamp, "offline": True,
                      "catalog_file": str(Path(catalog_file).resolve())}
    if source or fetched_at:
        raise ValueError("--catalog-source and --catalog-fetched-at require --catalog-file")
    kinds = ("text", "video") if model_type == "all" else (model_type,)
    rows, sources, times = [], [], []
    # Ignore environment proxies: requests must not pick up proxy credentials.
    opener = build_opener(ProxyHandler({}), _NoRedirect())
    for kind in kinds:
        url = BASE_URL + "?type=" + kind
        request = Request(url, headers={"Accept": "application/json", "User-Agent": "askdodo-cli/0.1.0"}, method="GET")
        try:
            with opener.open(request, timeout=20) as response:
                raw = response.read(MAX_BYTES + 1)
        except (HTTPError, URLError, OSError) as exc:
            raise CatalogError("Public catalog request failed: " + str(exc)) from exc
        if len(raw) > MAX_BYTES:
            raise CatalogError("Catalog exceeds the 16 MiB limit")
        rows.extend(_rows(_loads(raw)))
        sources.append(url)
        times.append(datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z"))
    return rows, {"source": sources[0] if len(sources) == 1 else sources,
                  "fetched_at": times[0] if len(times) == 1 else dict(zip(kinds, times)), "offline": False}
