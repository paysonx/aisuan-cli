# aisuan-server 多阶段镜像：静态编译（CGO_ENABLED=0，modernc SQLite 无需 C 编译器），
# 运行镜像仅含二进制、CA 证书与时区数据。
FROM golang:1.27-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux

# 先复制依赖清单，利用 Docker 层缓存。
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/aisuan-server ./cmd/aisuan-server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S aisuan \
    && adduser -S -G aisuan -h /var/lib/aisuan-server aisuan \
    && mkdir -p /var/lib/aisuan-server \
    && chown aisuan:aisuan /var/lib/aisuan-server \
    && chmod 700 /var/lib/aisuan-server

COPY --from=build /out/aisuan-server /usr/local/bin/aisuan-server

USER aisuan
VOLUME ["/var/lib/aisuan-server"]
EXPOSE 8080

# 内网基础版默认无鉴权，监听全部网卡由宿主机防火墙/安全组控制访问范围。
ENTRYPOINT ["aisuan-server"]
CMD ["--listen", ":8080", "--data-dir", "/var/lib/aisuan-server"]
