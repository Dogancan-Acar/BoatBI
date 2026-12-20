# Vite çıktısı mimariden bağımsız statik dosyalardır; derleme makinenin kendi
# mimarisinde çalışır ($BUILDPLATFORM), son aşama yalnız kopyalar (QEMU gerekmez).
FROM --platform=$BUILDPLATFORM node:22-alpine AS build
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY index.html tsconfig.json vite.config.ts ./
COPY src src
COPY public public
RUN npm run build
FROM nginx:1.27-alpine
COPY --from=build /app/dist/ /usr/share/nginx/html/
