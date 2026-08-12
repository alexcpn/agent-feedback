FROM golang:1.24-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/af-control ./cmd/af-control

FROM alpine:3.21

RUN addgroup -S af && adduser -S -G af af
COPY --from=build /out/af-control /usr/local/bin/af-control
USER af
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/af-control"]
