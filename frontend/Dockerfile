FROM node:24.11.1-alpine AS development
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build
CMD ["npm", "run", "start", "--", "--host", "0.0.0.0", "--port", "4200"]
