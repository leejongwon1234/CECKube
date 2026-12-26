FROM golang:1.24 AS builder
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
COPY pkg/ pkg/
RUN CGO_ENABLED=0 GOOS=linux go build -o /manager ./cmd/main.go && \
    CGO_ENABLED=0 GOOS=linux go build -o /placement-extender ./cmd/placement-extender

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /manager /manager
COPY --from=builder /placement-extender /placement-extender
USER 65532:65532
ENTRYPOINT ["/manager"]
