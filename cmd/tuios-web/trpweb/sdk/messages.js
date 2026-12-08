import { defineMessage, field } from "./codec.js";
export const FrameType = {
    FRAME_TYPE_UNSPECIFIED: 0,
    FRAME_TYPE_STREAM_OPEN: 1,
    FRAME_TYPE_ERROR: 2,
    FRAME_TYPE_PING: 3,
    FRAME_TYPE_PONG: 4,
    FRAME_TYPE_HELLO: 8,
    FRAME_TYPE_WELCOME: 9,
    FRAME_TYPE_AUTH: 10,
    FRAME_TYPE_AUTH_RESULT: 11,
    FRAME_TYPE_AUTH_CHALLENGE: 12,
    FRAME_TYPE_VERB: 16,
    FRAME_TYPE_VERB_RESULT: 17,
    FRAME_TYPE_EVENT: 18,
    FRAME_TYPE_ATTACH: 19,
    FRAME_TYPE_PANE_OUTPUT_HEADER: 32,
    FRAME_TYPE_PANE_OUTPUT: 33,
    FRAME_TYPE_PANE_STATE: 34,
    FRAME_TYPE_PANE_STATE_ACK: 35,
    FRAME_TYPE_INPUT: 36,
    FRAME_TYPE_INPUT_ACK: 37,
    FRAME_TYPE_PRESENCE: 38,
    FRAME_TYPE_IMAGE_BEGIN: 48,
    FRAME_TYPE_IMAGE_CHUNK: 49,
    FRAME_TYPE_IMAGE_REF: 50,
    FRAME_TYPE_IMAGE_HAVE: 51,
    FRAME_TYPE_TRANSFER_OFFER: 56,
    FRAME_TYPE_TRANSFER_ACCEPT: 57,
    FRAME_TYPE_TRANSFER_CHUNK: 58,
    FRAME_TYPE_TRANSFER_END: 59,
    FRAME_TYPE_AGENT: 64,
};
export const Family = {
    FAMILY_UNSPECIFIED: 0,
    FAMILY_CONTROL: 1,
    FAMILY_EVENTS: 2,
    FAMILY_PANE_OUTPUT: 3,
    FAMILY_INPUT: 4,
    FAMILY_GRAPHICS: 5,
    FAMILY_TRANSFER: 6,
    FAMILY_FORWARD: 7,
    FAMILY_ATTACH: 8,
    FAMILY_DAEMON: 9,
    FAMILY_PANE_STATE: 10,
};
export const ErrorCode = {
    ERROR_CODE_OK: 0,
    ERROR_CODE_PROTOCOL: 1,
    ERROR_CODE_NOT_AUTHORIZED: 2,
    ERROR_CODE_TIMEOUT: 3,
    ERROR_CODE_NOT_ALLOWED: 4,
};
export const ENUMS = {
    FrameType,
    Family,
    ErrorCode,
};
export const StreamOpen = defineMessage("StreamOpen", 1, [
    field(1, "family", "family", "enum", false, "Family"),
    field(2, "pane", "pane", "string", false, ""),
    field(3, "transfer", "transfer", "uint64", false, ""),
]);
export const Error = defineMessage("Error", 2, [
    field(1, "code", "code", "enum", false, "ErrorCode"),
    field(2, "message", "message", "string", false, ""),
]);
export const Ping = defineMessage("Ping", 3, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "time", "time", "uint64", false, ""),
]);
export const Pong = defineMessage("Pong", 4, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "time", "time", "uint64", false, ""),
]);
export const PaneSeq = defineMessage("PaneSeq", undefined, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "seq", "seq", "uint64", false, ""),
]);
export const Hello = defineMessage("Hello", 8, [
    field(1, "version", "version", "uint64", false, ""),
    field(2, "caps", "caps", "uint64", false, ""),
    field(3, "resume_token", "resumeToken", "bytes", false, ""),
    field(4, "panes", "panes", "message", true, "PaneSeq"),
    field(5, "build", "build", "string", false, ""),
]);
export const Welcome = defineMessage("Welcome", 9, [
    field(1, "session_id", "sessionId", "bytes", false, ""),
    field(2, "resume_token", "resumeToken", "bytes", false, ""),
    field(3, "caps", "caps", "uint64", false, ""),
    field(4, "resumed", "resumed", "bool", false, ""),
    field(5, "principal", "principal", "string", false, ""),
]);
export const Auth = defineMessage("Auth", 10, [
    field(1, "sig", "sig", "bytes", false, ""),
]);
export const AuthResult = defineMessage("AuthResult", 11, [
    field(1, "ok", "ok", "bool", false, ""),
    field(2, "message", "message", "string", false, ""),
]);
export const AuthChallenge = defineMessage("AuthChallenge", 12, [
    field(1, "nonce", "nonce", "bytes", false, ""),
]);
export const Verb = defineMessage("Verb", 16, [
    field(1, "id", "id", "uint64", false, ""),
    field(2, "name", "name", "string", false, ""),
    field(3, "params", "params", "bytes", false, ""),
]);
export const VerbResult = defineMessage("VerbResult", 17, [
    field(1, "id", "id", "uint64", false, ""),
    field(2, "result", "result", "bytes", false, ""),
    field(3, "error", "error", "string", false, ""),
]);
export const Event = defineMessage("Event", 18, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "type", "type", "string", false, ""),
    field(3, "session", "session", "string", false, ""),
    field(4, "window", "window", "string", false, ""),
    field(5, "host", "host", "string", false, ""),
    field(6, "unix_ms", "unixMs", "int64", false, ""),
    field(7, "json", "json", "bytes", false, ""),
    field(8, "agent_state", "agentState", "message", false, "AgentState"),
    field(9, "gap_reason", "gapReason", "string", false, ""),
    field(10, "boot_id", "bootId", "string", false, ""),
]);
export const Attach = defineMessage("Attach", 19, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "ack", "ack", "uint64", false, ""),
    field(3, "data", "data", "bytes", false, ""),
    field(4, "more", "more", "bool", false, ""),
    field(5, "pane", "pane", "string", false, ""),
    field(6, "pane_seq", "paneSeq", "uint64", false, ""),
]);
export const PaneOutputHeader = defineMessage("PaneOutputHeader", 32, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "seq", "seq", "uint64", false, ""),
    field(3, "gap", "gap", "bool", false, ""),
    field(4, "replay", "replay", "bytes", false, ""),
]);
export const Style = defineMessage("Style", undefined, [
    field(1, "fg", "fg", "uint32", false, ""),
    field(2, "bg", "bg", "uint32", false, ""),
    field(3, "attrs", "attrs", "uint32", false, ""),
    field(4, "underline_color", "underlineColor", "uint32", false, ""),
    field(5, "link", "link", "string", false, ""),
]);
export const Run = defineMessage("Run", undefined, [
    field(1, "col", "col", "uint32", false, ""),
    field(2, "style", "style", "uint32", false, ""),
    field(3, "text", "text", "string", false, ""),
]);
export const Row = defineMessage("Row", undefined, [
    field(1, "y", "y", "uint32", false, ""),
    field(2, "runs", "runs", "message", true, "Run"),
]);
export const Cursor = defineMessage("Cursor", undefined, [
    field(1, "x", "x", "uint32", false, ""),
    field(2, "y", "y", "uint32", false, ""),
    field(3, "hidden", "hidden", "bool", false, ""),
    field(4, "shape", "shape", "uint32", false, ""),
    field(5, "blink", "blink", "bool", false, ""),
]);
export const PaneState = defineMessage("PaneState", 34, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "base_seq", "baseSeq", "uint64", false, ""),
    field(3, "new_seq", "newSeq", "uint64", false, ""),
    field(4, "cursor", "cursor", "message", false, "Cursor"),
    field(5, "styles", "styles", "message", true, "Style"),
    field(6, "rows", "rows", "message", true, "Row"),
    field(7, "cols", "cols", "uint32", false, ""),
    field(8, "rows_total", "rowsTotal", "uint32", false, ""),
    field(9, "scrolled", "scrolled", "uint32", false, ""),
    field(10, "title", "title", "string", false, ""),
]);
export const PaneStateAck = defineMessage("PaneStateAck", 35, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "seq", "seq", "uint64", false, ""),
    field(3, "output", "output", "uint64", false, ""),
]);
export const Input = defineMessage("Input", 36, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "data", "data", "bytes", false, ""),
]);
export const InputAck = defineMessage("InputAck", 37, [
    field(1, "seq", "seq", "uint64", false, ""),
]);
export const Presence = defineMessage("Presence", 38, [
    field(1, "seq", "seq", "uint64", false, ""),
    field(2, "focused", "focused", "string", false, ""),
    field(3, "visible", "visible", "string", true, ""),
    field(4, "cols", "cols", "uint32", false, ""),
    field(5, "rows", "rows", "uint32", false, ""),
    field(6, "active", "active", "bool", false, ""),
]);
export const ImageBegin = defineMessage("ImageBegin", 48, [
    field(1, "image", "image", "uint64", false, ""),
    field(2, "hash", "hash", "bytes", false, ""),
    field(3, "size", "size", "uint64", false, ""),
    field(4, "format", "format", "string", false, ""),
    field(5, "width", "width", "uint32", false, ""),
    field(6, "height", "height", "uint32", false, ""),
    field(7, "preview", "preview", "bool", false, ""),
]);
export const ImageChunk = defineMessage("ImageChunk", 49, [
    field(1, "image", "image", "uint64", false, ""),
    field(2, "offset", "offset", "uint64", false, ""),
    field(3, "data", "data", "bytes", false, ""),
]);
export const ImageRef = defineMessage("ImageRef", 50, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "hash", "hash", "bytes", false, ""),
    field(3, "seq", "seq", "uint64", false, ""),
    field(4, "image_id", "imageId", "uint32", false, ""),
    field(5, "placement_id", "placementId", "uint32", false, ""),
    field(6, "cols", "cols", "uint32", false, ""),
    field(7, "rows", "rows", "uint32", false, ""),
]);
export const ImageHave = defineMessage("ImageHave", 51, [
    field(1, "hashes", "hashes", "bytes", true, ""),
]);
export const TransferOffer = defineMessage("TransferOffer", 56, [
    field(1, "transfer", "transfer", "uint64", false, ""),
    field(2, "name", "name", "string", false, ""),
    field(3, "size", "size", "uint64", false, ""),
    field(4, "mode", "mode", "uint32", false, ""),
    field(5, "mtime_unix_ms", "mtimeUnixMs", "int64", false, ""),
    field(6, "hash", "hash", "bytes", false, ""),
    field(7, "path", "path", "string", false, ""),
]);
export const TransferAccept = defineMessage("TransferAccept", 57, [
    field(1, "transfer", "transfer", "uint64", false, ""),
    field(2, "offset", "offset", "uint64", false, ""),
    field(3, "refuse", "refuse", "bool", false, ""),
    field(4, "reason", "reason", "string", false, ""),
]);
export const TransferChunk = defineMessage("TransferChunk", 58, [
    field(1, "transfer", "transfer", "uint64", false, ""),
    field(2, "offset", "offset", "uint64", false, ""),
    field(3, "data", "data", "bytes", false, ""),
]);
export const TransferEnd = defineMessage("TransferEnd", 59, [
    field(1, "transfer", "transfer", "uint64", false, ""),
    field(2, "hash", "hash", "bytes", false, ""),
    field(3, "ok", "ok", "bool", false, ""),
    field(4, "error", "error", "string", false, ""),
]);
export const AgentState = defineMessage("AgentState", undefined, [
    field(1, "pane", "pane", "string", false, ""),
    field(2, "state", "state", "string", false, ""),
    field(3, "harness", "harness", "string", false, ""),
    field(4, "title", "title", "string", false, ""),
    field(5, "tokens", "tokens", "uint64", false, ""),
    field(6, "unix_ms", "unixMs", "int64", false, ""),
    field(7, "session", "session", "string", false, ""),
]);
export const AgentStart = defineMessage("AgentStart", undefined, [
    field(1, "harness", "harness", "string", false, ""),
    field(2, "prompt", "prompt", "string", false, ""),
    field(3, "cwd", "cwd", "string", false, ""),
    field(4, "session", "session", "string", false, ""),
    field(5, "name", "name", "string", false, ""),
]);
export const Approval = defineMessage("Approval", undefined, [
    field(1, "id", "id", "string", false, ""),
    field(2, "pane", "pane", "string", false, ""),
    field(3, "kind", "kind", "string", false, ""),
    field(4, "question", "question", "string", false, ""),
    field(5, "options", "options", "string", true, ""),
    field(6, "answer", "answer", "string", false, ""),
]);
export const Mail = defineMessage("Mail", undefined, [
    field(1, "id", "id", "uint64", false, ""),
    field(2, "from", "from", "string", false, ""),
    field(3, "to", "to", "string", false, ""),
    field(4, "text", "text", "string", false, ""),
    field(5, "unix_ms", "unixMs", "int64", false, ""),
]);
export const Agent = defineMessage("Agent", 64, [
    field(1, "start", "start", "message", false, "AgentStart"),
    field(2, "state", "state", "message", false, "AgentState"),
    field(3, "approval", "approval", "message", false, "Approval"),
    field(4, "mail", "mail", "message", false, "Mail"),
]);
export const BY_FRAME_TYPE = new Map([
    [1, StreamOpen],
    [2, Error],
    [3, Ping],
    [4, Pong],
    [8, Hello],
    [9, Welcome],
    [10, Auth],
    [11, AuthResult],
    [12, AuthChallenge],
    [16, Verb],
    [17, VerbResult],
    [18, Event],
    [19, Attach],
    [32, PaneOutputHeader],
    [34, PaneState],
    [35, PaneStateAck],
    [36, Input],
    [37, InputAck],
    [38, Presence],
    [48, ImageBegin],
    [49, ImageChunk],
    [50, ImageRef],
    [51, ImageHave],
    [56, TransferOffer],
    [57, TransferAccept],
    [58, TransferChunk],
    [59, TransferEnd],
    [64, Agent],
]);
