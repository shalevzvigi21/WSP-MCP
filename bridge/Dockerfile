FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /bridge .

FROM gcr.io/distroless/static-debian12
COPY --from=build /bridge /bridge
ENV DATA_DIR=/data LISTEN=0.0.0.0:8765
ENTRYPOINT ["/bridge"]
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["/bridge", "healthcheck"]
