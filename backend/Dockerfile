# Derleme aşamaları derleyen makinenin kendi mimarisinde çalışır ($BUILDPLATFORM);
# Go hedef mimari için çapraz derler. Böylece x86 CI'da ARM imajı emülasyonsuz üretilir.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
FROM deps AS build
ARG TARGETOS
ARG TARGETARCH
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /api ./cmd/api
# Son aşamada RUN yok: hedef mimaride komut çalıştırmak (QEMU) gerekmez.
FROM alpine:3.23
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /api /usr/local/bin/api
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
CMD ["serve"]
