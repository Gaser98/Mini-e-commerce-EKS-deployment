import http from "k6/http";
import { check, sleep } from "k6";

export const options = {
  stages: [
    { duration: "10s", target: 15 },
    { duration: "30s", target: 25 },
    { duration: "10s", target: 0 },
  ],
  thresholds: {
    http_req_failed: ["rate<0.01"],
    http_req_duration: ["p(95)<500"],
  },
};

const BASE_URL = __ENV.BASE_URL || "http://localhost:8080";
const TOKEN = __ENV.AUTH_TOKEN || "";
const PRODUCT_ID = Number(__ENV.PRODUCT_ID || "1");

export default function () {
  // 70% catalog reads, 20% readiness/health, 10% authenticated order reads
  const r = Math.random();
  if (r < 0.70) {
    const res = http.get(`${BASE_URL}/products?limit=20&offset=0`);
    check(res, { "products 200": (x) => x.status === 200 });
  } else if (r < 0.90) {
    const res = http.get(`${BASE_URL}/products/${PRODUCT_ID}`);
    check(res, { "product detail 200": (x) => x.status === 200 });
  } else if (TOKEN) {
    const res = http.get(`${BASE_URL}/orders`, {
      headers: { Authorization: `Bearer ${TOKEN}` },
    });
    check(res, { "orders list 200": (x) => x.status === 200 });
  } else {
    const res = http.get(`${BASE_URL}/readyz`);
    check(res, { "readyz 200": (x) => x.status === 200 });
  }
  sleep(0.05);
}
