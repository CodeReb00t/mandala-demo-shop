# One image definition for every shop service. Pick the binary with --build-arg SERVICE=orders.
FROM golang:1.27.4-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The .git folder is copied too, so Go embeds the commit SHA (vcs.revision) in the binary.
# The service reports it as service.version, which tells vaidya exactly which code is deployed.
RUN git config --global --add safe.directory /src
ARG SERVICE
RUN test -n "$SERVICE" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/app ./${SERVICE}

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
