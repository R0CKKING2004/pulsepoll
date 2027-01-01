FROM node:24-alpine AS ui
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ .
RUN npm run build && cp index.html ../backend/public/
FROM golang:1.24 AS api
WORKDIR /src
COPY backend/go.* ./
RUN go mod download
COPY backend/*.go ./
RUN CGO_ENABLED=0 go build -buildvcs=false -o /pulse .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=api /pulse .
COPY --from=ui /src/backend/public ./public
USER 10001
EXPOSE 8080
CMD ["./pulse"]
