"""Command parsing, public catalog orchestration, and stable exit codes."""

import argparse
import json
import sys
from decimal import Decimal, InvalidOperation

from . import __version__
from .catalog import CatalogError, load_catalog
from .output import render


class UsageError(ValueError):
    pass


class Parser(argparse.ArgumentParser):
    def __init__(self, *args, **kwargs):
        kwargs.setdefault("allow_abbrev", False)
        super().__init__(*args, **kwargs)

    def error(self, message):
        raise UsageError(message)


def _integer(value):
    try:
        number = int(value)
    except ValueError as exc:
        raise argparse.ArgumentTypeError("must be an integer") from exc
    if number < 0:
        raise argparse.ArgumentTypeError("must be nonnegative")
    return number


def _positive(value):
    number = _integer(value)
    if number == 0:
        raise argparse.ArgumentTypeError("must be positive")
    return number


def _money(value):
    try:
        number = Decimal(value)
    except InvalidOperation as exc:
        raise argparse.ArgumentTypeError("must be a decimal USD amount") from exc
    if not number.is_finite() or number < 0:
        raise argparse.ArgumentTypeError("must be a finite nonnegative USD amount")
    if len(value) > 100 or abs(number.as_tuple().exponent) > 100 or number.adjusted() > 30:
        raise argparse.ArgumentTypeError("USD amount is too large or precise")
    return number


def _privacy_options(parser):
    parser.add_argument("--require-zdr", action="store_true", help="Require declared zero data retention")
    parser.add_argument("--require-tee", action="store_true", help="Require a declared trusted execution environment")


def _parser():
    parser = Parser(prog="askdodo", description="Read-only AskDodo public model discovery and estimates (no key required).",
                    epilog="Global options, accepted anywhere: --json, --catalog-file PATH, --catalog-source SOURCE, --catalog-fetched-at TIMESTAMP")
    parser.add_argument("--version", action="version", version="askdodo " + __version__)
    commands = parser.add_subparsers(dest="command", required=True)
    models = commands.add_parser("models", help="Find text and video models")
    models.add_argument("action_or_id", nargs="?", choices=["show"])
    models.add_argument("model_id", nargs="?")
    models.add_argument("--type", choices=["text", "video"], default="all")
    models.add_argument("--search", help="Search model IDs or names")
    _privacy_options(models)
    privacy = commands.add_parser("privacy", help="Inspect a text route's declared privacy")
    privacy.add_argument("ids", nargs=1, metavar="ID")
    privacy.set_defaults(type="text")
    _privacy_options(privacy)
    for name in ("price", "compare"):
        command = commands.add_parser(name, help="Estimate one model" if name == "price" else "Compare alternatives at the same workload")
        types = command.add_subparsers(dest="type", required=True)
        for kind in ("video", "text"):
            item = types.add_parser(kind)
            item.add_argument("ids", nargs=1 if name == "price" else "+", metavar="ID")
            item.add_argument("--budget-usd", type=_money)
            if kind == "video":
                item.add_argument("--seconds", type=_positive, action="append", help="Exact duration; repeat for independent scenarios (default: 5)")
                item.add_argument("--resolution", default="720p")
                item.add_argument("--aspect-ratio", default="16:9")
                item.add_argument("--audio", choices=["on", "off"], default="on")
                item.add_argument("--clips", type=_positive, default=1)
            else:
                item.add_argument("--input-tokens", type=_integer, required=True)
                item.add_argument("--output-tokens", type=_integer, required=True)
                item.add_argument("--requests", type=_positive, default=1)
                _privacy_options(item)
    return parser


def parse_args(argv):
    # Extract global flags first so they also work after nested subcommands.
    common = Parser(add_help=False, allow_abbrev=False)
    common.add_argument("--json", action="store_true")
    common.add_argument("--catalog-file")
    common.add_argument("--catalog-source")
    common.add_argument("--catalog-fetched-at")
    options, remainder = common.parse_known_args(argv)
    args = _parser().parse_args(remainder)
    for key, value in vars(options).items():
        setattr(args, key, value)
    if args.catalog_file is not None and not args.catalog_file.strip():
        raise UsageError("--catalog-file must be a nonempty file path")
    defaults = {"ids": [], "search": None, "require_zdr": False, "require_tee": False,
                "seconds": [5], "resolution": "720p", "aspect_ratio": "16:9", "audio": True,
                "clips": 1, "budget_usd": None, "input_tokens": 0, "output_tokens": 0, "requests": 1}
    for key, value in defaults.items():
        if not hasattr(args, key) or getattr(args, key) is None:
            setattr(args, key, value)
    if isinstance(args.audio, str):
        args.audio = args.audio == "on"
    if args.command == "models":
        if args.action_or_id == "show":
            if not args.model_id:
                raise UsageError("models show requires a model ID")
            if args.search:
                raise UsageError("--search cannot be combined with models show")
            args.command, args.ids = "show", [args.model_id]
        elif args.model_id:
            raise UsageError("Use models show ID to inspect one model")
    if args.command == "compare" and len(args.ids) < 2:
        raise UsageError("compare requires at least two model IDs")
    if len(args.ids) != len(set(args.ids)):
        raise UsageError("Model IDs must not be repeated")
    if args.command in ("price", "compare") and args.type == "text" and not (args.input_tokens or args.output_tokens):
        raise UsageError("At least one token count must be positive")
    if (args.require_zdr or args.require_tee) and args.type != "text":
        raise UsageError("Privacy filters require --type text")
    return args


def _error(code, message, hint):
    print(json.dumps({"code": code, "message": message, "hint": hint}, ensure_ascii=True, allow_nan=False), file=sys.stderr)


def _json_decimal(value):
    if isinstance(value, Decimal) and value.is_finite():
        return str(value)
    raise TypeError("Catalog contains an unsupported JSON value")


def main(argv=None):
    try:
        args = parse_args(sys.argv[1:] if argv is None else argv)
        rows, metadata = load_catalog(args.type, args.catalog_file, args.catalog_source, args.catalog_fetched_at)
        from .domain import evaluate
        payload, code = evaluate(args, rows)
        payload = dict(payload, schema_version=1, submitted=False, **metadata)
        # Missing/ambiguous rows still carry useful structured per-model evidence.
        if not payload.get("results") or all(row.get("status") in ("missing", "ambiguous") for row in payload["results"]):
            _error(code or 3, "No catalog results match this query", "Check the exact model ID, type, and filters.")
            return code or 3
        output = json.dumps(payload, ensure_ascii=True, allow_nan=False, default=_json_decimal) if args.json else render(payload)
        print(output)
        return code
    except ValueError as exc:
        _error(2, str(exc), "Run askdodo --help or the relevant subcommand with --help.")
        return 2
    except CatalogError as exc:
        _error(5, str(exc), "Retry the public catalog or explicitly select a timestamped --catalog-file.")
        return 5
    except KeyboardInterrupt:
        _error(5, "Catalog query interrupted", "Retry the read-only command.")
        return 5
    except Exception as exc:
        _error(5, "Catalog structure could not be processed: " + str(exc), "Check the catalog or snapshot structure.")
        return 5
