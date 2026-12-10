FROM golang:1.26-alpine AS build
ARG TARGET=api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -o /out/app ./cmd/${TARGET}

FROM alpine:3.21
COPY --from=build /out/app /usr/local/bin/hookline
USER nobody
ENTRYPOINT ["hookline"]
