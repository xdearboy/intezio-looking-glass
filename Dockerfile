
FROM oven/bun:1-alpine AS builder
WORKDIR /app
ARG VITE_NODE_IDS=
ARG VITE_LG_DE_URL=
ARG VITE_LG_DE_IP=
ARG VITE_LG_EE_URL=
ARG VITE_LG_EE_IP=
ARG VITE_LG_NL_URL=
ARG VITE_LG_NL_IP=
ARG VITE_LG_PL_URL=
ARG VITE_LG_PL_IP=
COPY package.json bun.lock* ./
RUN bun install --frozen-lockfile
COPY . .
RUN bun run build

FROM nginx:alpine AS runner

COPY nginx.conf /etc/nginx/nginx.conf
COPY --from=builder /app/dist /usr/share/nginx/html
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
