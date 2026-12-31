FROM golang:1.27.5 AS tuios-build

WORKDIR /go/src/app
COPY . .

# Both commands. The image shipped only the multiplexer, so the web terminal
# could not be run from it at all: there was no binary to point an entrypoint
# at. They are built in one stage because they share a module and a download.
#
# VERSION and COMMIT are passed by docker-publish.yml from the tag, so the
# image's `tuios --version` names its release instead of "dev".
ARG VERSION=dev
ARG COMMIT=none
RUN go mod download &&\
  go run ./scripts/deferoverlay &&\
  LDFLAGS="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.builtBy=docker" &&\
  CGO_ENABLED=0 GOFLAGS="$(scripts/goflags.sh)" go build -overlay=.dev/overlay/overlay.json -trimpath -ldflags "$LDFLAGS $(scripts/ldflags.sh)" -o /go/bin/tuios ./cmd/tuios &&\
  CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o /go/bin/tuios-web ./cmd/tuios-web

# RUN go vet -v
# RUN go test -v


FROM gcr.io/distroless/static-debian11:nonroot

ENV TERM=xterm-256color
COPY --from=tuios-build /go/bin/tuios /
COPY --from=tuios-build /go/bin/tuios-web /
ENTRYPOINT ["/tuios"]

# The web terminal is run by naming it, rather than by being the default:
#
#   docker run --rm -p 7681:7681 --entrypoint /tuios-web <image> \
#     --host 0.0.0.0 --auto-tls --random-password
#
# A published port needs a bind on every interface, and tuios-web refuses
# --no-auth there, so a container always needs a password: --random-password
# prints one at start, and --password-file reads one from a mounted file.
#
# Neither the host nor --insecure is baked in, and that is the whole point of
# leaving it to the command line. tuios-web serves a shell, and it refuses a
# non-loopback bind in clear text or with no password on purpose. An image that arrived already listening on 0.0.0.0 would turn
# that refusal into a default, and anyone who ran it to see what it did would
# be publishing a terminal. The operator passes the host when they know their
# network, and passes TLS or says --insecure in the same breath.
#
# There is no EXPOSE for the same reason. The default entrypoint is the
# multiplexer, which serves no port, so a port declared here would be
# describing something this image does not do unless it is asked to.
#
# The base stays distroless nonroot. A base with a shell would need an explicit
# USER, and the container would otherwise offer a root shell to whoever reaches
# the terminal it is serving.
