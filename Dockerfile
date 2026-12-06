FROM golang:1.25-alpine AS build
ARG TARGET=api
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /out/app ./cmd/${TARGET}

FROM alpine:3.21
COPY --from=build /out/app /usr/local/bin/hookline
USER nobody
ENTRYPOINT ["hookline"]
