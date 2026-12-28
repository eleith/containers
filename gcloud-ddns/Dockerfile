FROM golang:1.27.4-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gcloud-ddns .

FROM alpine:3.23

RUN apk add --no-cache ca-certificates
COPY --from=build /gcloud-ddns /usr/local/bin/gcloud-ddns

USER 65534:65534

ENTRYPOINT ["/usr/local/bin/gcloud-ddns"]
