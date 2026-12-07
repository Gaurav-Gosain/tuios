"""The proto3 JSON mapping of the TRP messages, with the field names of the schema.

The conformance suite (section 13 of the spec) compares decoded messages in
this form. 64-bit integers are strings, bytes are base64 and enums are their
names. Fields with their default value are left out.
"""

from __future__ import annotations

import base64
import math
from typing import Any

from .codec import Field, Message
from .messages import ENUMS, MESSAGES

_INT64 = {"int64", "uint64", "sint64", "fixed64", "sfixed64"}
_INT32 = {"int32", "uint32", "sint32", "fixed32", "sfixed32"}
_RANGES = {
    "int32": (-(1 << 31), (1 << 31) - 1),
    "sint32": (-(1 << 31), (1 << 31) - 1),
    "sfixed32": (-(1 << 31), (1 << 31) - 1),
    "uint32": (0, (1 << 32) - 1),
    "fixed32": (0, (1 << 32) - 1),
    "int64": (-(1 << 63), (1 << 63) - 1),
    "sint64": (-(1 << 63), (1 << 63) - 1),
    "sfixed64": (-(1 << 63), (1 << 63) - 1),
    "uint64": (0, (1 << 64) - 1),
    "fixed64": (0, (1 << 64) - 1),
    "enum": (-(1 << 31), (1 << 31) - 1),
}


def _scalar_to_json(f: Field, v: Any) -> Any:
    k = f.kind
    if k in _INT64:
        return str(v)
    if k == "bytes":
        return base64.b64encode(v).decode("ascii")
    if k == "enum":
        for name, num in ENUMS[f.type_name].items():
            if num == v:
                return name
        return v
    if k in ("double", "float"):
        if math.isnan(v):
            return "NaN"
        if math.isinf(v):
            return "Infinity" if v > 0 else "-Infinity"
        return v
    if k == "message":
        return to_json(v)
    return v


def to_json(m: Message) -> dict[str, Any]:
    """Return the proto3 JSON value of m."""
    out: dict[str, Any] = {}
    for f in m.FIELDS:
        v = getattr(m, f.attr)
        if f.repeated:
            if v:
                out[f.name] = [_scalar_to_json(f, x) for x in v]
        elif f.kind == "message":
            if v is not None:
                out[f.name] = to_json(v)
        elif v:
            out[f.name] = _scalar_to_json(f, v)
    return out


def _json_name(name: str) -> str:
    parts = name.split("_")
    return parts[0] + "".join(p[:1].upper() + p[1:] for p in parts[1:])


def _int_from_json(f: Field, v: Any) -> int:
    if isinstance(v, bool):
        raise ValueError(f"{f.name}: a bool is not a number")
    if isinstance(v, str):
        s = v.strip()
        if not s or s != v:
            raise ValueError(f"{f.name}: {v!r} is not a number")
        try:
            n = int(s)
        except ValueError:
            x = float(s)
            if not x.is_integer():
                raise ValueError(f"{f.name}: {v!r} is not an integer") from None
            n = int(x)
    elif isinstance(v, float):
        if not v.is_integer():
            raise ValueError(f"{f.name}: {v!r} is not an integer")
        n = int(v)
    elif isinstance(v, int):
        n = v
    else:
        raise ValueError(f"{f.name}: {v!r} is not a number")
    lo, hi = _RANGES[f.kind]
    if not lo <= n <= hi:
        raise ValueError(f"{f.name}: {n} is out of range")
    return n


def _scalar_from_json(f: Field, v: Any) -> Any:
    k = f.kind
    if k == "message":
        if not isinstance(v, dict):
            raise ValueError(f"{f.name}: want an object")
        return from_json(f.type_name, v)
    if k == "string":
        if not isinstance(v, str):
            raise ValueError(f"{f.name}: want a string")
        return v
    if k == "bytes":
        if not isinstance(v, str):
            raise ValueError(f"{f.name}: want base64 text")
        s = v.replace("-", "+").replace("_", "/")
        s += "=" * (-len(s) % 4)
        return base64.b64decode(s, validate=True)
    if k == "bool":
        if not isinstance(v, bool):
            raise ValueError(f"{f.name}: want true or false")
        return v
    if k == "enum":
        if isinstance(v, str):
            vals = ENUMS[f.type_name]
            if v not in vals:
                raise ValueError(f"{f.name}: {v!r} is not a value of {f.type_name}")
            return vals[v]
        return _int_from_json(f, v)
    if k in ("double", "float"):
        if v in ("NaN", "Infinity", "-Infinity"):
            return float(v.replace("Infinity", "inf"))
        return float(v)
    return _int_from_json(f, v)


def from_json(name: str, value: dict[str, Any]) -> Message:
    """Build the message name from its proto3 JSON value."""
    cls = MESSAGES.get(name)
    if cls is None:
        raise ValueError(f"unknown message {name!r}")
    if not isinstance(value, dict):
        raise ValueError(f"{name}: want an object")
    m = cls()
    names: dict[str, Field] = {}
    for f in cls.FIELDS:
        names[f.name] = f
        names[_json_name(f.name)] = f
    seen: set[str] = set()
    for key, v in value.items():
        f = names.get(key)
        if f is None:
            raise ValueError(f"{name}: unknown field {key!r}")
        if f.name in seen:
            raise ValueError(f"{name}: field {f.name} given twice")
        seen.add(f.name)
        if v is None:
            continue
        if f.repeated:
            if not isinstance(v, list):
                raise ValueError(f"{name}.{f.name}: want a list")
            setattr(m, f.attr, [_scalar_from_json(f, x) for x in v])
        else:
            setattr(m, f.attr, _scalar_from_json(f, v))
    return m
