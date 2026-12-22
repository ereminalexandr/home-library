# Сборка интерфейса: Node собирает статику, nginx её раздаёт.
#   docker build -t library/web:0.2.0 web/

FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# Вариант nginx, который работает не от root и слушает порт 8080.
FROM nginxinc/nginx-unprivileged:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
