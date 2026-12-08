export class PinMismatch extends Error {
    constructor(message = "the server key does not match the pin") {
        super(message);
        this.name = "PinMismatch";
    }
}
export class ConnectionClosed extends Error {
    code;
    reason;
    constructor(message, code, reason = "") {
        super(message);
        this.name = "ConnectionClosed";
        this.code = code;
        this.reason = reason;
    }
}
