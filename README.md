# Order Tracker

REST API สำหรับสร้างและดูคำสั่งซื้อ (order) เขียนด้วย Go และเก็บข้อมูลใน MongoDB
เป็นโปรเจกต์ฝึกงาน (learning project)

> **ใครเป็นคนสร้าง:** โค้ดและเอกสารในโปรเจกต์นี้สร้างด้วย Claude Code (AI coding agent)
> เจ้าของโปรเจกต์เป็นผู้ตรวจ รัน และอธิบายโค้ดทุกส่วนด้วยตัวเอง

---

## สัญญาของระบบ (contract)

สัญญาคือข้อตกลงที่ระบบต้องทำตาม ส่วนอื่นของระบบ (client, worker, เทสต์) จะยึดหัวข้อนี้เป็นหลัก
ถ้าโค้ดกับหัวข้อนี้ไม่ตรงกัน ถือว่าโค้ดผิด

### 1. เอกสารใน collection `orders`

| field | ชนิดใน MongoDB | กติกา |
|---|---|---|
| `_id` | ObjectId | MongoDB driver สร้างให้ ใน API แสดงเป็น `id` (สตริง hex 24 ตัว) |
| `items` | array | 1–100 รายการ |
| `items[].sku` | string | 1–64 ตัว ใช้ได้เฉพาะ `A-Z a-z 0-9 - _` |
| `items[].qty` | int64 | 1–10,000 |
| `items[].unitPriceSatang` | int64 | 0–100,000,000 (สูงสุด 1 ล้านบาท) |
| `totalSatang` | int64 | เซิร์ฟเวอร์คำนวณเอง = ผลรวมของ `qty × unitPriceSatang` client ส่งค่านี้มาไม่ได้ |
| `status` | string | `pending` หรือ `processed` เปลี่ยนได้ทางเดียว: `pending` → `processed` |
| `createdAt` | date | เวลา UTC ความละเอียดระดับมิลลิวินาที |
| `updatedAt` | date | เวลา UTC ความละเอียดระดับมิลลิวินาที |

**เงินเป็นจำนวนเต็มหน่วยสตางค์เสมอ** (100 สตางค์ = 1 บาท) ไม่ใช้ทศนิยม (float)
เพราะ float เก็บค่าบางค่าไม่ตรง เช่น 0.1 + 0.2 ไม่เท่ากับ 0.3 พอดี

เพดานตัวเลขเลือกให้ `totalSatang` สูงสุดเป็น 100 × 10,000 × 100,000,000 = 10^14
ค่านี้น้อยกว่า 2^53 (ประมาณ 9 × 10^15) จึง:
- ไม่ล้น int64
- client ภาษา JavaScript อ่านตัวเลขจาก JSON ได้ตรง

### 2. API

ทุก request และ response ที่มี body ใช้ JSON (`Content-Type: application/json`)

#### `POST /orders`: สร้าง order

Request body:

```json
{
  "items": [
    { "sku": "BOOK-001", "qty": 2, "unitPriceSatang": 35000 }
  ]
}
```

- body ใหญ่สุด 64 KiB
- field ที่ไม่อยู่ในสัญญา (เช่น `totalSatang`, `status`) ทำให้ได้ 400
- หลัง JSON object ต้องไม่มีข้อมูลอื่นต่อท้าย

| รหัส | ความหมาย |
|---|---|
| 201 | สร้างแล้ว body = `{"id":"…","status":"pending"}` และ header `Location: /orders/{id}` |
| 400 | JSON ผิดรูปแบบ, มี field ที่ไม่รู้จัก, หรือค่าไม่ผ่านกติกา |
| 413 | body ใหญ่เกิน 64 KiB |
| 415 | `Content-Type` ไม่ใช่ `application/json` |
| 500 | บันทึกลงฐานข้อมูลไม่สำเร็จ |

#### `GET /orders/{id}`: ดู order

| รหัส | ความหมาย |
|---|---|
| 200 | พบ order body เป็นเอกสารเต็ม (ดูตัวอย่างด้านล่าง) |
| 400 | `id` ไม่ใช่สตริง hex 24 ตัว |
| 404 | ไม่พบ order |
| 500 | อ่านฐานข้อมูลไม่สำเร็จ |

```json
{
  "id": "6743a1f0c2b9e4a1d0f3b2c1",
  "items": [ { "sku": "BOOK-001", "qty": 2, "unitPriceSatang": 35000 } ],
  "totalSatang": 70000,
  "status": "pending",
  "createdAt": "2026-11-29T04:15:00.123Z",
  "updatedAt": "2026-11-29T04:15:00.123Z"
}
```

#### `GET /healthz`: process ยังทำงานอยู่ไหม (liveness)

ตอบ 200 `{"status":"ok"}` เสมอเมื่อ process ยังตอบได้ **ไม่แตะฐานข้อมูล**
เหตุผล: ถ้า healthz เช็กฐานข้อมูลด้วย เวลาฐานข้อมูลล่ม Kubernetes จะ restart แอปซ้ำๆ ทั้งที่แอปไม่ได้ผิด

#### `GET /readyz`: พร้อมรับงานไหม (readiness)

ping MongoDB ภายในเวลา `DB_TIMEOUT`

| รหัส | ความหมาย |
|---|---|
| 200 | `{"status":"ready"}` |
| 503 | ping ไม่ผ่าน |

#### รูปแบบ error (ใช้เหมือนกันทุก endpoint)

```json
{ "error": { "code": "validation_failed", "message": "items[0].qty: must be between 1 and 10000" } }
```

| `code` | ใช้กับรหัส |
|---|---|
| `invalid_body` | 400 |
| `validation_failed` | 400 |
| `invalid_id` | 400 |
| `not_found` | 404 |
| `body_too_large` | 413 |
| `unsupported_media_type` | 415 |
| `internal` | 500 (ไม่บอกรายละเอียดภายในให้ client รายละเอียดอยู่ใน log) |
| `not_ready` | 503 |

ถ้าเรียก method ที่ไม่รองรับ (เช่น `DELETE /orders`) `net/http` ของ Go จะตอบ 405 เอง
body ของกรณีนี้เป็นข้อความธรรมดา ไม่ใช่รูปแบบด้านบน (ดู Known limitations)

### 3. Event `orders.created` (ขั้น 4 จะส่งจริง ขั้น 1 เขียนไว้เป็นสัญญาเท่านั้น)

- topic: `orders.created`
- key: `orderId` ใช้ key นี้เพื่อให้ event ของ order เดียวกันลง partition เดียวกันเสมอ
- value:

```json
{ "schemaVersion": 1, "orderId": "6743a1f0c2b9e4a1d0f3b2c1", "totalSatang": 70000, "createdAt": "2026-11-29T04:15:00.123Z" }
```

event ไม่มี `items` เพราะ worker อ่านรายละเอียดจากฐานข้อมูลได้เอง
`schemaVersion` มีไว้ให้เปลี่ยนรูปแบบ event ในอนาคตได้โดย consumer รู้ว่ากำลังอ่านรุ่นไหน

### 4. นโยบายเมื่อบันทึก MongoDB สำเร็จแต่ส่ง Kafka ไม่สำเร็จ (ใช้ตั้งแต่ขั้น 4)

1. ตอบ client ด้วย 201 ตามปกติ เพราะ order ถูกบันทึกแล้วจริง
2. log error พร้อม `orderId`
3. order นั้นจะอยู่ในสถานะ `pending` และ **ไม่มีส่วนใดของระบบส่ง event ซ้ำให้**
   order นั้นจะค้างเป็น `pending` จนกว่าจะมีคนแก้ด้วยมือ หรือจนกว่าจะทำ reconciler (ขั้น 4b)
   ขั้น 4b ยังไม่อยู่ในแผน จะทำเมื่อเจ้าของสั่งเท่านั้น

### 5. Configuration (environment variable)

| ตัวแปร | ต้องตั้งไหม | ค่าตั้งต้น | ใช้ทำอะไร |
|---|---|---|---|
| `MONGO_URI` | ต้อง | – | connection string ของ MongoDB |
| `MONGO_DB` | ไม่ต้อง | `orders` | ชื่อ database |
| `HTTP_ADDR` | ไม่ต้อง | `:8080` | ที่อยู่ที่ HTTP server ฟัง |
| `DB_TIMEOUT` | ไม่ต้อง | `3s` | เวลาสูงสุดของการเรียกฐานข้อมูลแต่ละครั้ง |
| `SHUTDOWN_TIMEOUT` | ไม่ต้อง | `10s` | เวลาสูงสุดที่รอ request ค้างให้จบตอนปิดโปรแกรม |
| `MONGO_TEST_URI` | เฉพาะตอนรัน integration test | – | ถ้าไม่ตั้ง integration test จะข้าม (skip) |
| `REDIS_ADDR` | ขั้น 3 | – | ยังไม่ใช้ในขั้น 1 |
| `KAFKA_BROKERS` | ขั้น 4 | – | ยังไม่ใช้ในขั้น 1 |

ค่าลับ (รหัสผ่าน) เก็บใน `.env` ซึ่ง git ไม่ติดตาม (อยู่ใน `.gitignore`)
ไฟล์ที่ commit คือ `.env.example` ซึ่งมีแค่ชื่อตัวแปรและค่าตัวอย่างที่ไม่ใช่รหัสจริง

---

## Known limitations

- **Event อาจหาย และ order อาจค้าง `pending`:** ถ้าส่ง Kafka ไม่สำเร็จหลังบันทึก MongoDB แล้ว
  ไม่มีตัวส่งซ้ำ (ดูนโยบายข้อ 4) ทางแก้ที่ยังไม่ได้ทำคือ transactional outbox + reconciler (ขั้น 4b)
- **ไม่มี idempotency key ฝั่ง client:** ถ้า client ส่ง `POST /orders` ซ้ำ (เช่น ลองใหม่หลัง timeout) จะได้ order ซ้ำ
- **ไม่มี DLQ (dead-letter queue):** event ที่ worker ประมวลผลไม่ได้ยังไม่มีที่พักแยก (ขั้น 4)
- **รหัสผ่าน MongoDB มองเห็นได้ผ่าน `docker inspect`:** MongoDB ชั่วคราวของขั้น 1 รับรหัสผ่านผ่าน `docker run --env-file .env`
  รหัสผ่านจึงไม่อยู่ในคำสั่งและใน history ของ shell แต่กลายเป็น environment variable ของ container
  ใครก็ตามที่สั่ง `docker inspect` กับ container นั้นได้จะเห็นรหัสผ่าน และค่าอื่นทุกตัวใน `.env` ก็เข้าไปใน container ด้วย
  ทางที่ปลอดภัยกว่าคือ `MONGO_INITDB_ROOT_PASSWORD_FILE` (image รองรับ `_FILE` ตาม https://hub.docker.com/_/mongo หัวข้อ Docker Secrets)
  แต่ทางนั้นต้องใช้ไฟล์รหัสผ่านแยก ซึ่งขัดกับกติกาของโปรเจกต์ที่ให้เก็บรหัสผ่านใน `.env` เท่านั้น เจ้าของจึงเลือกใช้ `--env-file`
- **API ต่อ MongoDB ด้วยผู้ใช้ root:** ผู้ใช้ที่ image สร้างจาก `MONGO_INITDB_ROOT_*` มีสิทธิ์ superuser
  ควรสร้างผู้ใช้ที่มีสิทธิ์อ่าน/เขียนเฉพาะ database `orders` ให้แอปใช้แทน (ยังไม่ได้ทำ)
- **ไม่มีการยืนยันตัวตน (authentication) ของ API:** ใครเรียกพอร์ต 8080 ได้ก็สร้าง order ได้
- **405 ไม่ใช้รูปแบบ error กลาง:** body ของ 405 มาจาก `net/http` เป็นข้อความธรรมดา
- **ไม่มีการแสดงรายการ order (list) หรือการแบ่งหน้า (pagination):** ดูได้ทีละ id เท่านั้น
- **sku ไม่ได้ตรวจกับแคตตาล็อกสินค้า:** ราคาต่อหน่วยมาจาก client ระบบเชื่อตามที่ส่งมา
