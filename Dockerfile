FROM node:24-alpine AS frontend
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend ./
RUN npm run build

FROM golang:1.27-alpine AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /vps-panel .

FROM alpine:3.23
COPY --from=backend /vps-panel /usr/local/bin/vps-panel
COPY --from=frontend /src/dist /public
ARG VERSION=dev
ENV PUBLIC_DIR=/public VERSION=$VERSION
ENTRYPOINT ["vps-panel"]
