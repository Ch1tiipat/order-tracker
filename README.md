# Order Tracker

REST API สำหรับสร้างและดูคำสั่งซื้อ (order) เขียนด้วย Go เก็บข้อมูลใน MongoDB
และใช้ Redis เป็น cache ของ `GET /orders/{id}` (ขั้น 3)
หลังสร้าง order แล้ว API ส่ง event ไป Kafka และ `orders-worker` เปลี่ยนสถานะเป็น `processed` (ขั้น 4)
`orders-api` และ `orders-worker` รันใน Kubernetes (kind) ได้ ส่วน MongoDB, Redis และ Kafka ยังอยู่ใน compose (ขั้น 5)
เป็นโปรเจกต์ฝึกงาน (learning project)

> **ใครเป็นคนสร้าง:** โค้ดและเอกสารในโปรเจกต์นี้สร้างด้วย Claude Code (AI coding agent)
> เจ้าของโปรเจกต์เป็นผู้ตรวจ รัน และอธิบายโค้ดทุกส่วนด้วยตัวเอง

**วันที่ในเอกสาร** เป็นเวลาท้องถิ่น Asia/Bangkok (UTC+7)
ผลวัดของ Claude Code ในขั้น 4 รันช่วง 23:49 ของ 2026-12-04 ถึง 00:05 ของ 2026-12-05 (ดูจากเวลาใน `git reflog`) จึงเขียนว่า `2026-12-04/05`
เวลา `createdAt`/`updatedAt` ใน JSON เป็น UTC (ลงท้ายด้วย `Z`)

---

## เริ่มต้นใช้งาน (Quick start)

> **สถานะ:** ยังไม่ได้ทดสอบจากศูนย์ (clone ใหม่แล้วทำตามทีละบรรทัด) จะอัปเดตหัวข้อนี้หลังทดสอบ
> ทดสอบบน Windows เท่านั้น ยังไม่ได้ทดสอบบน macOS หรือ Linux

หัวข้อนี้เปิดทั้งระบบด้วย docker compose บนเครื่องเดียว
**ทุกคำสั่งในหัวข้อนี้รันใน Git Bash** (ไม่ใช่ PowerShell) เพื่อใช้ shell เดียวกับ smoke test
ถ้าจะดูรายละเอียดของแต่ละบริการ ดูหัวข้อ "รันทั้งระบบด้วย docker compose" ด้านล่าง

### 1. สิ่งที่ต้องมีก่อน

| เครื่องมือ | ใช้ทำอะไร |
|---|---|
| Docker Desktop (เปิดไว้ก่อนเริ่ม) | รัน MongoDB, Redis, Kafka, orders-api และ orders-worker |
| Git for Windows (มี Git Bash มาด้วย) | clone และรันคำสั่งทั้งหมดในหัวข้อนี้ |
| curl และ openssl | มากับ Git Bash แล้ว ไม่ต้องติดตั้งแยก |

เวอร์ชันบนเครื่องของเจ้าของ (ยังไม่ได้ทดสอบจากศูนย์): Windows 10.0.26300, Docker Desktop 4.100.1 (Engine 29.9.3),
Docker Compose v5.7.1, Git 2.52.0.windows.1, curl 8.17.0

หน่วยความจำ: `mem_limit` ใน `compose.yaml` รวมกันได้ 2,612 MiB (mongo 1g, kafka 1g, kafka-init 368m ซึ่งรันแล้วจบ, redis 128m, api 35m, worker 33m)
นี่คือเพดาน ไม่ใช่ค่าที่ใช้จริง ค่าที่วัดได้อยู่ใน Known limitations
พอร์ตที่ต้องว่าง: 27017, 6379, 9092, 8080, 8081 (ผูกกับ `127.0.0.1` เท่านั้น)

### 2. clone

```bash
git clone https://github.com/Ch1tiipat/order-tracker.git
cd order-tracker
```

### 3. สร้าง `.env`

`.env` เก็บรหัสผ่าน git ไม่ติดตามไฟล์นี้ ห้าม commit
compose ต้องการ 3 ค่า: `MONGO_INITDB_ROOT_USERNAME`, `MONGO_INITDB_ROOT_PASSWORD`, `REDIS_PASSWORD`
**ค่าตัวอย่างใน `.env.example` (`change-me-...`) ต้องเปลี่ยนทั้ง 3 ค่า**

กติกาของค่า:
- **ตัวอักษรกับตัวเลขเท่านั้น** เพราะ `compose.yaml` นำรหัสผ่านไปต่อใน URI ของ MongoDB โดยไม่ encode
- **บันทึกเป็น LF** (ไม่ใช่ CRLF)
- ค่าอื่นใน `.env` ใช้กับ `go run` และเทสต์เท่านั้น ไม่ต้องแก้ถ้าใช้แค่ compose

วิธีหลัก: ให้ `openssl` สร้างรหัสผ่านแล้วใส่ลงไฟล์ โดยไม่พิมพ์รหัสออกจอ

```bash
cp .env.example .env
sed -i "s/^MONGO_INITDB_ROOT_USERNAME=.*/MONGO_INITDB_ROOT_USERNAME=ordersadmin/" .env
sed -i "s/^MONGO_INITDB_ROOT_PASSWORD=.*/MONGO_INITDB_ROOT_PASSWORD=$(openssl rand -hex 16)/" .env
sed -i "s/^REDIS_PASSWORD=.*/REDIS_PASSWORD=$(openssl rand -hex 16)/" .env
grep -cE '^(MONGO_INITDB_ROOT_USERNAME|MONGO_INITDB_ROOT_PASSWORD|REDIS_PASSWORD)=change-me' .env   # ต้องได้ 0
grep -c $'\r' .env                                                                                  # ต้องได้ 0 (ไม่มี CRLF)
```

- `openssl rand -hex 16` ให้ตัวอักษร `0-9 a-f` 32 ตัว จึงผ่านกติกาข้างบน
- คำสั่ง `grep -c` พิมพ์แค่จำนวนบรรทัด ไม่พิมพ์ค่า
- ทางเลือก: เปิด `.env` ด้วย editor แก้ 3 ค่าเอง แล้วบันทึกเป็น LF จากนั้นรัน `grep -c` สองบรรทัดข้างบนเพื่อตรวจ

**ตั้งรหัสผ่านก่อน `up` ครั้งแรก** ถ้าเปลี่ยนทีหลัง MongoDB จะยังใช้รหัสเดิม (ดู "ถ้าพังให้ดูตรงไหน")

### 4. เปิดระบบ

```bash
docker compose config --quiet
docker compose up -d --build --wait
docker compose ps
```

- `config --quiet` ตรวจไฟล์และตัวแปรโดยไม่พิมพ์ค่า **ห้ามรัน `docker compose config` แบบไม่ใส่ `--quiet`** เพราะจะพิมพ์รหัสผ่าน
- `--wait` รอจนบริการที่มี healthcheck ผ่าน
- ใน `ps` ควรเห็น `mongo`, `redis`, `kafka` เป็น `(healthy)` และ `orders-api`, `orders-worker` เป็น `Up` (สองตัวนี้ไม่มี healthcheck ใน compose)

### 5. รัน smoke test

```bash
bash scripts/smoke-test.sh
echo "exit code: $?"
```

ผ่านทุกขั้นจะได้บรรทัด `ผ่านครบทุกขั้น` และ exit code `0` ถ้าล้มจะบอกขั้นที่ล้ม (`[a] ล้ม: ...`) และ exit code `1`

| ขั้น | ตรวจอะไร | ถ้าล้ม แปลว่า |
|---|---|---|
| 0 | `/healthz` ของ api (8080) และ worker (8081) ตอบ | ยังไม่ได้ `up` หรือ container หยุด |
| a | `/readyz` ของทั้งสองตัวได้ 200 | ต่อ MongoDB ไม่ได้ |
| b | `POST /orders` ได้ 201 พร้อม `Location` และ `id` | API บันทึก order ไม่ได้ |
| c | order เปลี่ยนเป็น `processed` ภายใน 40 วินาที | Kafka หรือ orders-worker ไม่ทำงาน |
| d | `X-Cache` เป็น `MISS` แล้วตามด้วย `HIT` | Redis ไม่ทำงาน (`BYPASS`) |
| e | id ที่ไม่มีอยู่ได้ 404 | API ตอบผิดสัญญา |

- **smoke test ทิ้งข้อมูลทดสอบ:** ทุกครั้งที่รันจะสร้าง order จริง 1 รายการ (sku `SMOKE-TEST`) ไว้ใน MongoDB และไม่ลบ
- ไม่อ่าน `.env` และไม่พิมพ์รหัสผ่าน ใช้แค่ HTTP ไปที่ `127.0.0.1:8080` และ `127.0.0.1:8081`
- ตัวเลือก (environment variable): `SMOKE_API_URL`, `SMOKE_WORKER_URL`, `SMOKE_POLL_TIMEOUT` (วินาที ค่าตั้งต้น 40)
  ยังไม่ได้ทดสอบกับ URL อื่นนอกจากค่าตั้งต้นของ compose
- ทำไมรอนานถึง 40 วินาที: อธิบายในคอมเมนต์ของขั้น c ใน `scripts/smoke-test.sh` (เกี่ยวกับ `CACHE_TTL` 30s)

### 6. ลองยิงด้วยมือ

```bash
curl -sS -i -X POST http://127.0.0.1:8080/orders -H 'Content-Type: application/json' --data '{"items":[{"sku":"BOOK-001","qty":2,"unitPriceSatang":35000}]}'
```

ควรได้ `HTTP/1.1 201 Created` และ header `Location: /orders/<id>` นำ id 24 ตัวนั้นมาใส่แทนค่าตัวอย่างด้านล่าง:

```bash
ORDER_ID=6743a1f0c2b9e4a1d0f3b2c1   # แทนด้วย id ที่ได้จาก POST
curl -sS -i http://127.0.0.1:8080/orders/$ORDER_ID
curl -sS -i http://127.0.0.1:8080/orders/$ORDER_ID
```

- ครั้งแรกควรได้ `X-Cache: MISS` และ `"status":"processed"` (worker มักทำงานเสร็จก่อนเรา GET)
- ครั้งที่สองควรได้ `X-Cache: HIT` ถ้าเว้นนานเกิน 30 วินาที (`CACHE_TTL`) จะเป็น `MISS` อีก
- ถ้าเห็น `"status":"pending"` ให้รอสักครู่แล้ว GET ใหม่

### 7. ปิดระบบ

```bash
docker compose down      # ลบ container และ network ข้อมูลใน volume ยังอยู่ เปิดใหม่ได้ด้วย up
docker compose down -v   # ลบ volume ด้วย: order ทั้งหมด, event ใน Kafka และผู้ใช้ root ของ MongoDB หายหมด
```

ใช้ `down` เป็นปกติ ใช้ `down -v` เมื่อต้องการเริ่มใหม่จริงๆ เช่น เปลี่ยนรหัสผ่าน MongoDB หลังเริ่มครั้งแรก

### ถ้าพังให้ดูตรงไหน

สามแถวแรกเป็นอาการที่บันทึกไว้ระหว่างขั้น 2–5 (ดู Known limitations) ส่วนแถวของ smoke test มาจากข้อความของสคริปต์

| อาการ | สาเหตุ | ทางแก้ |
|---|---|---|
| ทุกคำสั่ง `docker compose` (รวม `ps`, `logs`, `down`) หยุดด้วย `required variable REDIS_PASSWORD is missing a value` | ไม่มี `.env` หรือ `.env` ไม่มีค่านี้ | ทำข้อ 3 ใหม่ ต้องรันในโฟลเดอร์เดียวกับ `compose.yaml` |
| เปลี่ยนรหัสผ่าน MongoDB ใน `.env` หลัง `up` ครั้งแรก แล้ว API ต่อ MongoDB ไม่ได้ (auth fail) | image ของ MongoDB สร้างผู้ใช้ root เฉพาะตอน volume ว่าง รหัสใหม่จึงไม่มีผลกับ MongoDB | ใส่รหัสเดิมกลับ หรือ `docker compose down -v` (**ลบข้อมูลทั้งหมด**) แล้ว `up` ใหม่ |
| API ต่อ MongoDB ไม่ได้ ทั้งที่ตั้งรหัสแล้ว | รหัสมีอักขระ `@ : / ? # [ ] %` | ใช้ตัวอักษรกับตัวเลขเท่านั้น แล้วทำตามแถวบน |
| smoke test ขั้น 0 บอกว่าต่อ `127.0.0.1:8080` ไม่ได้ | ยังไม่ได้ `up` หรือ container หยุด | `docker compose up -d --build --wait` แล้วดู `docker compose ps` |
| smoke test ขั้น c ล้ม | Kafka หรือ worker หยุด | `docker compose ps` แล้ว `docker compose logs orders-worker` |
| smoke test ขั้น d ล้มด้วย `BYPASS` | orders-api ใช้ Redis ไม่ได้ | `docker compose ps redis` แล้ว `docker compose logs orders-api` |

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

Response header `X-Cache` (ขั้น 3) บอกว่าคำตอบมาจากไหน:

| ค่า | ความหมาย |
|---|---|
| `HIT` | ได้จาก Redis ไม่ได้อ่าน MongoDB |
| `MISS` | ไม่มีใน Redis (หรือค่าใน Redis เสียรูป) อ่าน MongoDB แล้วเก็บลง Redis ให้ครั้งต่อไป |
| `BYPASS` | cache ปิด (`REDIS_ADDR` ว่าง) หรือ Redis error/timeout อ่าน MongoDB อย่างเดียว ไม่เขียน Redis |

- 200 และ 404 มี header นี้ ส่วน 400 และ 500 ไม่มี
- 404 ไม่ถูกเก็บลง Redis (ครั้งต่อไปจึงอ่าน MongoDB อีก)
- ถ้าเขียน Redis ไม่สำเร็จหลังอ่าน MongoDB ได้แล้ว ยังตอบ 200 และ `MISS` ตามปกติ แล้ว log ระดับ warn
- Redis ล่มต้องไม่ทำให้ GET ล้ม: ตอบจาก MongoDB ด้วย `BYPASS`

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

ping MongoDB ภายในเวลา `DB_TIMEOUT` **ไม่เช็ก Redis และไม่เช็ก Kafka**
เหตุผล: Redis เป็นแค่ cache ถ้า Redis ล่ม API ยังตอบจาก MongoDB ได้ จึงไม่ควรถูกถอดออกจากการรับงาน
Kafka ก็เช่นกัน: นโยบายข้อ 4 ให้ POST ตอบ 201 ได้แม้ Kafka ล่ม (decision D5)

#### `orders-worker`: `GET /healthz` และ `GET /readyz` (พอร์ต 8081)

รูปแบบเดียวกับ API: `/healthz` ตอบ 200 เสมอ และ `/readyz` ping MongoDB (ไม่เช็ก Kafka เพราะ reader ต่อใหม่เอง)
มีไว้ให้ probe ของ Kubernetes ในขั้น 5 เพราะอิมเมจ distroless รันคำสั่งข้างในไม่ได้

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

### 3. Event `orders.created` (ส่งจริงตั้งแต่ขั้น 4)

- topic: `orders.created` มี 3 partition, replication factor 1 (มี broker เดียว)
- key: `orderId` ใช้ key นี้เพื่อให้ event ของ order เดียวกันลง partition เดียวกันเสมอ
  ฝั่งส่งใช้ hash แบบ murmur2 (`kafka.Murmur2Balancer`) ซึ่งเป็นแบบเดียวกับ client ภาษา Java
- value:

```json
{ "schemaVersion": 1, "orderId": "6743a1f0c2b9e4a1d0f3b2c1", "totalSatang": 70000, "createdAt": "2026-11-29T04:15:00.123Z" }
```

event ไม่มี `items` เพราะ worker อ่านรายละเอียดจากฐานข้อมูลได้เอง
`schemaVersion` มีไว้ให้เปลี่ยนรูปแบบ event ในอนาคตได้โดย consumer รู้ว่ากำลังอ่านรุ่นไหน

**ฝั่งอ่าน (`orders-worker`, consumer group `orders-worker`):**

การส่งเป็นแบบ at-least-once หมายความว่า event หนึ่งตัวอาจมาถึง worker มากกว่า 1 ครั้ง
(เช่น worker ดับหลังอัปเดต MongoDB แต่ก่อน commit offset) worker จึงต้องรับ event ซ้ำได้:

- อัปเดตด้วย `UpdateOne` คำสั่งเดียว filter `{_id, status: "pending"}` แล้ว `$set` `status: "processed"` และ `updatedAt`
  event ซ้ำจึงไม่เปลี่ยนอะไร (`ModifiedCount = 0`)
- หลังอัปเดต ลบ key `order:v1:<orderId>` ใน Redis (ลบทุกครั้ง แม้ event ซ้ำ)
- commit offset หลังประมวลผลเสร็จเท่านั้น

| ข้อความ | ทำอะไร | commit? |
|---|---|---|
| ปกติ (order ยัง `pending`) | เปลี่ยนเป็น `processed` แล้วลบ key | commit |
| event ซ้ำ หรือ order ไม่มีอยู่ | ไม่เปลี่ยนอะไร log ว่า `already processed` หรือ `not found` แล้วลบ key | commit |
| JSON พัง, `schemaVersion` ไม่ใช่ 1, `orderId` ผิดรูปแบบ | log error แล้วข้าม (ยังไม่มี DLQ) | commit |
| MongoDB ล่มหรือ timeout | ลองข้อความเดิมซ้ำ รอ 200ms แล้วเพิ่มทีละเท่าจนถึง 5s ไม่ไปข้อความถัดไป | ไม่ commit จนกว่าจะสำเร็จ |
| ลบ key ใน Redis ไม่สำเร็จ | log warn แล้วพึ่ง `CACHE_TTL` | commit |
| commit offset ไม่สำเร็จ | log error แล้วทำต่อ ถ้าได้ข้อความเดิมอีกครั้งก็ไม่เสียหาย | – |

ที่ต้องลองข้อความเดิมซ้ำแทนการข้ามไป: Kafka เก็บ offset เดียวต่อ partition
ถ้า commit ข้อความถัดไป จะนับว่าข้อความที่ล้มเหลวทำเสร็จแล้วด้วย และ order นั้นจะค้าง `pending`

### 4. นโยบายเมื่อบันทึก MongoDB สำเร็จแต่ส่ง Kafka ไม่สำเร็จ (ใช้ตั้งแต่ขั้น 4)

1. ตอบ client ด้วย 201 ตามปกติ เพราะ order ถูกบันทึกแล้วจริง
2. log error พร้อม `orderId` (ข้อความ `publish orders.created failed, order stays pending`)
3. order นั้นจะอยู่ในสถานะ `pending` และ **ไม่มีโค้ดส่วนใดของเราส่ง event ซ้ำให้** (kafka-go อาจยังส่งข้อความที่เข้าคิวแล้ว ดูด้านล่าง)
   order นั้นจะค้างเป็น `pending` จนกว่าจะมีคนแก้ด้วยมือ หรือจนกว่าจะทำ reconciler (ขั้น 4b)
   ขั้น 4b ยังไม่อยู่ในแผน จะทำเมื่อเจ้าของสั่งเท่านั้น

การส่งรอได้นานสูงสุด `KAFKA_TIMEOUT` (ค่าตั้งต้น 2s) และไม่ถูกยกเลิกแม้ client ตัดการเชื่อมต่อไปก่อน

**หลัง log error ข้อความอาจถูกส่งทีหลังหรือไม่ก็ได้** ในการทดสอบของเจ้าของ ข้อความไม่ถูกเขียนลง Kafka

- **การทดสอบของเจ้าของ (2026-12-05 Asia/Bangkok):** ปิด Kafka แล้ว POST ได้ 201 ใน 2.075 วินาที
  log มี `publish orders.created failed, order stays pending` และ `context deadline exceeded` ส่วน `/readyz` ของ API ยังได้ 200
  เปิด Kafka แล้วรอเกิน 30 วินาที order ยัง `pending` และ log ของ worker ไม่มี orderId นั้น
  `LOG-END-OFFSET` ของทั้ง 3 partition เท่าเดิมก่อนและหลัง (373/296/340) แปลว่าไม่มีข้อความถูกเขียนลง Kafka
- **การรันของ Claude Code (2026-12-04/05 Asia/Bangkok):** POST 4 ครั้งตอน Kafka ปิด ต่อมา 1 order ในนั้นเป็น `processed`
  **ยังไม่ได้ยืนยันกลไก** ว่าเกิดจากการส่งทีหลังจริงหรือไม่
- **สิ่งที่โค้ดของ kafka-go v0.4.51 (`writer.go`) ยืนยันได้:**
  - ถ้าข้อความเข้า batch แล้ว (บรรทัด 1045–1054 ซึ่ง `BatchSize: 1` ส่งเข้าคิวทันที) goroutine เบื้องหลังเป็นตัวส่ง
    `produce` ใช้ `context.Background()` กับ `WriteTimeout` (บรรทัด 730) ไม่ใช่ ctx ของผู้เรียก
    และลองซ้ำได้สูงสุด `MaxAttempts` ซึ่งค่าตั้งต้นคือ 10 (บรรทัด 794, 1110–1165)
  - เมื่อ ctx ของผู้เรียกหมดเวลา `WriteMessages` คืน `ctx.Err()` ทันที (บรรทัด 675–676) โดยไม่ยกเลิก batch นั้น
    ข้อความจึงอาจถูกเขียนลง Kafka หลังจาก log error ได้ ถ้า Kafka กลับมาก่อนที่การลองซ้ำจะหมด
  - ถ้าหมดเวลาก่อนเข้า batch (เช่น ตอนขอข้อมูล partition ด้วย ctx ของผู้เรียกที่บรรทัด 651) ข้อความไม่ถูกส่งเลย
  - ถ้าลองซ้ำครบแล้วยังล้ม หรือได้ error ที่ไม่ใช่ชั่วคราว (บรรทัด 1162–1164) ข้อความก็ไม่ถูกส่ง
  - เอกสารใน `writer.go` บรรทัด 601–608 เขียนว่า "they might also still be written after this method has already returned"
  - ผมยังไม่ได้ตรวจว่าการทดสอบแต่ละครั้งเข้ากรณีไหน
- **สรุป:** ไม่มีโค้ดของเราส่ง event ซ้ำ แต่ kafka-go อาจยังส่งข้อความที่เข้าคิวแล้ว
  ต้องเปิดดู order จริงก่อนแก้ด้วยมือ (ดู walkthrough-4 ข้อ 4.6)

### 5. Configuration (environment variable)

| ตัวแปร | ต้องตั้งไหม | ค่าตั้งต้น | ใช้ทำอะไร |
|---|---|---|---|
| `MONGO_URI` | ต้อง | – | connection string ของ MongoDB |
| `MONGO_DB` | ไม่ต้อง | `orders` | ชื่อ database |
| `HTTP_ADDR` | ไม่ต้อง | `:8080` | ที่อยู่ที่ HTTP server ฟัง |
| `DB_TIMEOUT` | ไม่ต้อง | `3s` | เวลาสูงสุดของการเรียกฐานข้อมูลแต่ละครั้ง |
| `SHUTDOWN_TIMEOUT` | ไม่ต้อง | `10s` | เวลาสูงสุดที่รอ request ค้างให้จบตอนปิดโปรแกรม |
| `MONGO_TEST_URI` | เฉพาะตอนรัน integration test | – | ถ้าไม่ตั้ง integration test จะข้าม (skip) |
| `REDIS_ADDR` | ไม่ต้อง | ว่าง | `host:port` ของ Redis ถ้าว่าง cache ปิด (ทุก GET เป็น `BYPASS`) |
| `REDIS_PASSWORD` | ไม่ต้อง | ว่าง | รหัสผ่านของ Redis (`requirepass`) |
| `REDIS_TIMEOUT` | ไม่ต้อง | `200ms` | เวลาสูงสุดของการเรียก Redis แต่ละครั้ง (เลือกเอง ไม่ได้วัด) |
| `CACHE_TTL` | ไม่ต้อง | `30s` | อายุของ order ใน Redis (เลือกเอง ไม่ได้วัด) |
| `REDIS_TEST_ADDR`, `REDIS_TEST_PASSWORD` | เฉพาะตอนรัน integration test ของ Redis | – | ถ้าไม่ตั้ง `REDIS_TEST_ADDR` เทสต์จะ skip |
| `KAFKA_BROKERS` | ต้องสำหรับ worker | ว่าง | `host:port` ของ Kafka คั่นด้วย `,` ถ้าว่าง API ไม่ส่ง event และ worker ไม่ยอมเริ่ม |
| `KAFKA_TIMEOUT` | ไม่ต้อง | `2s` | เวลาสูงสุดของการส่ง event 1 ครั้ง (API) และการ commit 1 ครั้ง (worker) เลือกตามแผนขั้น 4 ยังไม่ได้วัด |
| `KAFKA_GROUP_ID` | ไม่ต้อง | `orders-worker` | consumer group ของ worker |
| `WORKER_HTTP_ADDR` | ไม่ต้อง | `:8081` | ที่อยู่ของ `/healthz` และ `/readyz` ของ worker |

ค่าลับ (รหัสผ่าน) เก็บใน `.env` ซึ่ง git ไม่ติดตาม (อยู่ใน `.gitignore`)
ไฟล์ที่ commit คือ `.env.example` ซึ่งมีแค่ชื่อตัวแปรและค่าตัวอย่างที่ไม่ใช่รหัสจริง

---

## Cache ของ `GET /orders/{id}` (ขั้น 3)

รูปแบบ cache-aside: handler ถาม Redis ก่อน ถ้าไม่มีจึงอ่าน MongoDB แล้วเขียนลง Redis
MongoDB เป็นข้อมูลหลักเสมอ ส่วน Redis เก็บสำเนาชั่วคราว

- key: `order:v1:<id>` (`v1` คือรุ่นของรูปแบบค่า ถ้าเปลี่ยนรูปแบบจะเปลี่ยน prefix แทนการอ่านค่าเก่าผิด)
- ค่า: JSON ของ order (field เดียวกับ response) หมดอายุตาม `CACHE_TTL`
- ค่าที่ decode ไม่ได้ ถือเป็น `MISS` แล้วถูกเขียนทับด้วยค่าจาก MongoDB
- Redis ตั้งเป็น cache ล้วน: ไม่มี persistence (`--save ""`, `--appendonly no`) และ `--maxmemory 64mb` กับ `allkeys-lru`

### ช่องว่างของ cache เก่า (stale cache)

ถ้าข้อมูลใน MongoDB เปลี่ยน แต่ key ใน Redis ยังไม่หมดอายุ `GET` จะเห็นค่าเก่าได้นานสูงสุด `CACHE_TTL`
- ขั้น 3 ยังไม่มี endpoint ที่แก้ order ช่องว่างนี้จึงเกิดเมื่อแก้ MongoDB ตรงๆ เท่านั้น (ดู walkthrough-3 ข้อ 4.5)
- ขั้น 4 worker เปลี่ยน `pending` เป็น `processed` แล้วลบ key ทำให้ปัญหานี้**ลดลง แต่ยังไม่หมด**
  (ทดสอบแล้วใน walkthrough-4 ข้อ 4.7: หลัง worker ทำงาน key หายและ GET ได้ `MISS` + `processed`)
  ยังมีช่องว่าง 2 แบบ:
  1. **race:** request A ไม่เจอใน cache แล้วอ่าน `pending` จาก MongoDB → worker อัปเดตเป็น `processed` และลบ key →
     A เขียน `pending` ลง Redis ทีหลัง ผลคือค่าเก่าค้างได้นานสูงสุด `CACHE_TTL`
  2. **ลบ key ไม่สำเร็จ:** ถ้า Redis ล่มหรือ timeout ตอน worker ลบ key ค่าเก่าค้างได้นานสูงสุด `CACHE_TTL`
     (worker log warn แล้ว commit ต่อ ไม่ลองลบซ้ำ: decision D3)
- TTL จึงเป็นเพดานของความเก่า ยิ่ง TTL สั้น ค่าเก่าค้างสั้น แต่ request ไปถึง MongoDB บ่อยขึ้น

---

## รันทั้งระบบด้วย docker compose (ขั้น 2–4)

ต้องมี Docker Desktop ที่เปิดอยู่ และไฟล์ `.env` (copy จาก `.env.example` แล้วแก้ค่า บันทึกเป็น LF)
compose อ่าน `.env` ข้าง `compose.yaml` เองเพื่อแทนค่า `${...}` และไม่ส่งไฟล์นี้ทั้งไฟล์เข้า container

| บริการ | อิมเมจ | พอร์ตบนเครื่อง | memory limit |
|---|---|---|---|
| `mongo` | `mongo:9.0.8-resolute` (`--wiredTigerCacheSizeGB 0.5`) | `127.0.0.1:27017` | `1g` |
| `redis` | `redis:8.12.0-trixie` (ไม่มี persistence, `maxmemory 64mb`, `allkeys-lru`, มีรหัสผ่าน) | `127.0.0.1:6379` | `128m` |
| `kafka` | `apache/kafka:4.4.0` (KRaft โหนดเดียว, heap `-Xmx512m -Xms512m`) | `127.0.0.1:9092` | `1g` (เจ้าของเลือกหลังวัดครั้งแรก เท่ากับ mongo) |
| `kafka-init` | `apache/kafka:4.4.0` สร้าง topic `orders.created` แล้วจบ (Exited 0) | – | `368m` |
| `orders-api` | build จาก `Dockerfile` target `api` (distroless, ผู้ใช้ uid 65532) แท็ก `step4` | `127.0.0.1:8080` | `35m` |
| `orders-worker` | build จาก `Dockerfile` target `worker` แท็ก `step4` | `127.0.0.1:8081` (health) | `33m` |

ขั้น 3 ต้องเพิ่ม `REDIS_PASSWORD` (ตัวอักษรและตัวเลขเท่านั้น) ใน `.env`
ถ้าไม่มี **ทุกคำสั่ง** `docker compose` (รวม `ps`, `logs`, `exec`, `down`) จะหยุดด้วย
`required variable REDIS_PASSWORD is missing a value`

ขั้น 4 ต้องเพิ่ม `KAFKA_BROKERS=127.0.0.1:9092` ใน `.env` (ใช้กับ `go run` เท่านั้น ไม่ใช่รหัสผ่าน)
ถ้าไม่ใส่ compose ยังทำงานได้ เพราะ `compose.yaml` ตั้ง `KAFKA_BROKERS` ของ container เอง

คำสั่ง (PowerShell ที่โฟลเดอร์โปรเจกต์):

```powershell
docker compose config --quiet     # ตรวจไฟล์และตัวแปร ไม่พิมพ์ค่าออกมา (ต้องใส่ --quiet ดู Known limitations)
docker compose up -d --build --wait
docker compose ps
docker compose logs orders-api
docker compose logs orders-worker
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kafka:19092 --describe --group orders-worker
docker compose exec mongo mongosh -u <ชื่อผู้ใช้> -p --authenticationDatabase admin orders
docker compose exec redis redis-cli   # รหัสมาจาก REDISCLI_AUTH ใน container ไม่ต้องพิมพ์
docker compose down               # ลบ container และ network ข้อมูลยังอยู่ใน volume
docker compose down -v            # ลบ volume ด้วย ข้อมูลหายหมด
```

- `orders-api` เริ่มหลังจาก healthcheck ของ `mongo` ผ่านแล้วเท่านั้น (`depends_on: condition: service_healthy`)
  แต่รอ `redis` แค่ให้ container เริ่ม (`service_started`) เพราะ API ทำงานได้โดยไม่มี cache
- healthcheck ของ `redis` คือ `redis-cli -e ping` โดยรหัสผ่านมาจาก env `REDISCLI_AUTH`
  ต้องมี `-e` เพราะถ้าไม่มี `redis-cli` จะ exit 0 แม้ได้ `NOAUTH`/`WRONGPASS` (ทดสอบกับ 8.12.0 เมื่อ 2026-12-02 Asia/Bangkok)
- ใน compose `orders-api` ต่อ Redis ที่ `redis:6379` ส่วน `REDIS_ADDR` ใน `.env` (`127.0.0.1:6379`) ใช้กับ `go run`
- ใน compose `orders-api` ต่อ MongoDB ที่ `mongo:27017` โดย `compose.yaml` ประกอบ `MONGO_URI` จาก `MONGO_INITDB_ROOT_*`
  ส่วน `MONGO_URI` ใน `.env` (ที่ชี้ `127.0.0.1`) ใช้เฉพาะตอนรัน `go run` บนเครื่อง
- ข้อมูล MongoDB อยู่ใน named volume `order-tracker_mongo-data`
- ข้อมูล Kafka (ข้อความ, topic, offset ที่ commit แล้ว) อยู่ใน named volume `order-tracker_kafka-data`
- `orders-api` และ `orders-worker` เริ่มหลัง `kafka-init` จบด้วย exit 0
  (`service_completed_successfully`) ซึ่ง `kafka-init` เองรอ healthcheck ของ `kafka` ผ่านก่อน
- healthcheck ของ `kafka` คือ `kafka-broker-api-versions.sh` ซึ่งถาม broker ผ่าน protocol จริง
  คำสั่งนี้เปิด JVM ใหม่ทุก 15 วินาที วัดได้ว่าใช้หน่วยความจำเพิ่มประมาณ 100–120 MiB ชั่วคราว (2026-12-04/05 Asia/Bangkok)
- **CLI ของ Kafka ใน container `kafka` สืบทอด `KAFKA_HEAP_OPTS` (`-Xms512m`)** (ตรวจด้วย `ps`)
  healthcheck และคำสั่งใน walkthrough จึงขึ้นต้นด้วย `env -u KAFKA_HEAP_OPTS` เพื่อใช้ค่าตั้งต้นของ script (`-Xmx256M`)

### Kafka listener: client ต่ออะไร ขึ้นกับว่า client รันอยู่ที่ไหน

client ของ Kafka ต่อสองจังหวะ: (1) ต่อที่อยู่ใน `KAFKA_BROKERS` (2) broker ตอบกลับด้วย advertised address
แล้ว client ต่อไปที่ address นั้นจริง advertised address จึงต้องใช้ได้จากที่ที่ client รันอยู่

| client | รันที่ไหน | `KAFKA_BROKERS` | broker ตอบกลับ |
|---|---|---|---|
| `go run ./cmd/orders-api`, `go run ./cmd/orders-worker` | Windows | `127.0.0.1:9092` (จาก `.env`) | `127.0.0.1:9092` (listener `PLAINTEXT_HOST`) |
| container `orders-api`, `orders-worker` | เครือข่ายของ compose | `kafka:19092` (ตั้งใน `compose.yaml`) | `kafka:19092` (listener `PLAINTEXT`) |
| Pod `orders-api`, `orders-worker` (ขั้น 5) | kind (node ต่อเข้าเครือข่ายของ compose แล้ว) | `kafka:19092` (ตั้งใน `k8s/configmap.yaml`) | `kafka:19092` (listener `PLAINTEXT` ไม่ต้องแก้ Kafka) |
| controller (KRaft) | ใน container `kafka` | – | `kafka:29093` (listener `CONTROLLER` ไม่ publish) |

ตรวจแล้ว (2026-12-04/05 Asia/Bangkok): โปรแกรมบน Windows ต่อ `127.0.0.1:9092` แล้วได้รายชื่อ broker เป็น `127.0.0.1:9092` และอ่าน event ได้
ถ้า container ใช้ `127.0.0.1:9092` จะต่อหาตัวเอง ถ้า Windows ใช้ `kafka:19092` จะแปลงชื่อไม่ได้

---

## Kubernetes ด้วย kind (ขั้น 5)

**ในคลัสเตอร์มีแค่ `orders-api` และ `orders-worker` (ทาง 5B)** ส่วน MongoDB, Redis และ Kafka อยู่ใน compose นอกคลัสเตอร์

- คลัสเตอร์ kind ชื่อ `order-tracker` มี node เดียว (`kind/cluster.yaml` ปัก `kindest/node:v1.37.0` ด้วย digest ของ kind v0.33.0)
- เจ้าของต่อ node ของ kind เข้าเครือข่ายของ compose **ด้วยมือ**:
  `docker network connect order-tracker_default order-tracker-control-plane`
  Pod จึงใช้ชื่อ `kafka:19092`, `mongo:27017`, `redis:6379` แบบเดียวกับ container ใน compose และไม่ต้องแก้ listener ของ Kafka
- การเชื่อมนี้**หายไป**เมื่อเครือข่ายของ compose ถูกสร้างใหม่ (เช่น หลัง `docker compose down` แล้ว `up`) หรือเมื่อสร้างคลัสเตอร์ใหม่ ต้องสั่งซ้ำทุกครั้ง
- ทุก object อยู่ใน namespace `order-tracker`
- ทุกคำสั่ง `kubectl` ใส่ `--context kind-order-tracker` กันการสั่งผิดคลัสเตอร์

| ไฟล์ | หน้าที่ |
|---|---|
| `kind/cluster.yaml` | ชื่อคลัสเตอร์ + node image ที่ปักด้วย digest ไม่มี `extraPortMappings` (ไม่เปิดพอร์ตของ host) |
| `k8s/namespace.yaml` | namespace `order-tracker` |
| `k8s/configmap.yaml` | ค่าที่ไม่ลับ (`orders-config`) ค่าเดียวกับที่ compose ใช้ |
| `k8s/secret.example.env` | **รูปแบบ**ของ Secret มีแค่ค่า `CHANGE_ME` ไม่ใช่ manifest อย่า `apply` ไฟล์นี้ |
| `k8s/api-deployment.yaml`, `k8s/api-service.yaml` | `orders-api` 1 replica + Service ClusterIP พอร์ต 8080 |
| `k8s/worker-deployment.yaml` | `orders-worker` 1 replica ไม่มี Service (พอร์ต 8081 มีไว้ให้ probe) |

### สร้างทั้งหมดตั้งแต่ศูนย์ (PowerShell ที่โฟลเดอร์โปรเจกต์)

ต้องมี kind v0.33.0 และ compose ต้องเปิดแค่บริการข้อมูล
**ห้ามเปิด** `orders-api`/`orders-worker` ของ compose หรือ `go run` worker พร้อมกัน เพราะใช้ consumer group `orders-worker` เดียวกัน

```powershell
docker compose up -d mongo redis kafka kafka-init
kind create cluster --config kind/cluster.yaml
docker network connect order-tracker_default order-tracker-control-plane

docker build --target api -t order-tracker/orders-api:step5 .
docker build --target worker -t order-tracker/orders-worker:step5 .
docker image save --platform linux/amd64 --output "$env:TEMP\orders-api-step5.tar" order-tracker/orders-api:step5
kind load image-archive "$env:TEMP\orders-api-step5.tar" --name order-tracker
docker image save --platform linux/amd64 --output "$env:TEMP\orders-worker-step5.tar" order-tracker/orders-worker:step5
kind load image-archive "$env:TEMP\orders-worker-step5.tar" --name order-tracker
Remove-Item "$env:TEMP\orders-api-step5.tar", "$env:TEMP\orders-worker-step5.tar"

kubectl --context kind-order-tracker apply -f k8s/namespace.yaml
```

- ใช้ `docker image save` + `kind load image-archive` เพราะ Docker Desktop ของเจ้าของใช้ containerd image store
  และ `kind load docker-image` ใช้ไม่ได้กับ store นี้ (https://kind.sigs.k8s.io/docs/user/known-issues/ หัวข้อ "Unable to `kind load` Docker Images")
- ตรวจ store ได้ด้วย `docker info -f '{{ .DriverStatus }}'` ถ้าได้ `[[driver-type io.containerd.snapshotter.v1]]` แปลว่าใช้ containerd

**Secret `orders-secrets`** สร้างจากไฟล์ `k8s/secret.local.env` ซึ่ง git ไม่ติดตาม (อยู่ใน `.gitignore`)
รูปแบบดูได้จาก `k8s/secret.example.env` ส่วนค่าจริงประกอบจากตัวแปรใน `.env` โดยไม่พิมพ์ค่าออกมา:

```powershell
git check-ignore -v k8s/secret.local.env   # ต้องได้ .gitignore:7:k8s/secret.local.env ก่อนไปต่อ
Get-Content .env | Where-Object { $_ -match '^[A-Za-z_][A-Za-z0-9_]*=' } | ForEach-Object {
  $name, $value = $_ -split '=', 2
  Set-Item -Path "Env:$name" -Value $value
}
$secretText = "MONGO_URI=mongodb://$($env:MONGO_INITDB_ROOT_USERNAME):$($env:MONGO_INITDB_ROOT_PASSWORD)@mongo:27017/?authSource=admin`nREDIS_PASSWORD=$($env:REDIS_PASSWORD)`n"
Set-Content -Path k8s\secret.local.env -Value $secretText -Encoding ascii -NoNewline
Remove-Variable secretText
kubectl --context kind-order-tracker -n order-tracker create secret generic orders-secrets --from-env-file=k8s/secret.local.env
kubectl --context kind-order-tracker -n order-tracker describe secret orders-secrets   # แสดงแค่จำนวนไบต์
Remove-Item k8s\secret.local.env
```

- `-NoNewline` กับ `` `n `` ทำให้ไฟล์เป็น LF เท่านั้น เอกสารของ `--from-env-file` ไม่ได้บอกว่าตัด `\r` ทิ้งหรือไม่
- `MONGO_URI` ใน Secret ชี้ `mongo:27017` เหมือนที่ `compose.yaml` ประกอบ ไม่ใช่ `127.0.0.1` แบบใน `.env`

แล้ว apply ทีละไฟล์ (อย่าใช้ `apply -f k8s/` เพราะโฟลเดอร์นี้มี `secret.example.env` ซึ่งไม่ใช่ manifest):

```powershell
kubectl --context kind-order-tracker apply -f k8s/configmap.yaml
kubectl --context kind-order-tracker apply -f k8s/api-deployment.yaml
kubectl --context kind-order-tracker apply -f k8s/api-service.yaml
kubectl --context kind-order-tracker apply -f k8s/worker-deployment.yaml
kubectl --context kind-order-tracker -n order-tracker get pods
kubectl --context kind-order-tracker -n order-tracker port-forward svc/orders-api 18080:8080   # หน้าต่างแยก
```

API อยู่ที่ `http://127.0.0.1:18080` (18080 ไม่ชนกับ 8080 ของ compose)

### 127.0.0.1 คือ "ตัวเอง" ของคนที่รันโค้ด

ที่อยู่ที่ถูกต้องขึ้นกับว่าโค้ดบรรทัดนั้นรันอยู่ที่ไหน:

| ต่ออะไร | Windows (`go run`) | container ใน compose | Pod ใน kind | Windows ผ่าน `kubectl port-forward` |
|---|---|---|---|---|
| Kafka | `127.0.0.1:9092` | `kafka:19092` | `kafka:19092` (หลัง `docker network connect`) | – (Kafka ไม่ได้อยู่ในคลัสเตอร์) |
| MongoDB | `127.0.0.1:27017` | `mongo:27017` | `mongo:27017` (หลัง `docker network connect`) | – |
| Redis | `127.0.0.1:6379` | `redis:6379` | `redis:6379` (หลัง `docker network connect`) | – |
| API | `127.0.0.1:8080` | `127.0.0.1:8080` (publish จาก compose) | Service `orders-api:8080` | `127.0.0.1:18080` → Service `orders-api` พอร์ต 8080 |

- ใน Pod `127.0.0.1` คือ Pod เอง พอร์ตที่ compose ผูกไว้กับ `127.0.0.1` ของ Windows (เช่น `127.0.0.1:9092`) จึงเข้าจาก Pod ไม่ได้
  เอกสารของ Docker: "If you include the localhost IP address (`127.0.0.1`) … only the Docker host can access the published container port" (https://docs.docker.com/engine/network/port-publishing/)
- ใน kind ทั้งสองโปรแกรมต้องฟังทุก IP ของ Pod เพราะ probe และ Service ต่อมาที่ IP ของ Pod
  - `HTTP_ADDR` (`:8080`) และ `WORKER_HTTP_ADDR` (`:8081`) จึงใช้ค่าตั้งต้นที่ไม่มี host และไม่ได้ใส่ใน ConfigMap
  - `go doc net.Listen`: ถ้า host ว่าง "Listen listens on all available unicast and anycast IP addresses of the local system"
  - ถ้าตั้งเป็น `127.0.0.1` probe จะล้ม แต่ `port-forward` ยังใช้ได้ ทำให้เข้าใจผิดว่าปกติ
- แถว Pod ใช้ได้เพราะ `docker network connect` เท่านั้น ถ้าไม่ได้สั่ง ชื่อ `kafka`, `mongo`, `redis` จะแปลงไม่ได้ใน Pod

### ข้อควรรู้จากการทดสอบ

- **`port-forward` ผูกกับ Pod ตัวเดียว:** เมื่อ Pod ถูกแทนที่ (ลบ Pod หรือ rollout) จะหลุดด้วย `lost connection to pod`
  และ `curl` ได้ `Empty reply from server` ต้องสั่ง `port-forward` ใหม่
- **ใช้ `curl.exe -sS`:** `-s` อย่างเดียวซ่อนข้อความ error ทำให้มองไม่เห็นว่าการเชื่อมต่อล้ม ส่วน `-S` แสดง error กลับมา
- **`crictl rmi` ลบทุกแท็กที่ชี้อิมเมจ ID เดียวกัน:** ตอนล้างแท็ก `:latest` ที่ทดสอบ แท็ก `step5` ใน node หายไปด้วย
  เพราะทั้งสองแท็กเป็นอิมเมจเดียวกัน ถ้าทำแบบนี้ต้อง `kind load image-archive` แท็ก `step5` ใหม่
- **อิมเมจ distroless ไม่มี shell:** `kubectl exec … -- sh` ใช้ไม่ได้ ดูข้อมูลผ่าน `logs`, `describe` และ endpoint HTTP แทน
- **แท็ก `:latest` ห้ามใช้:** Pod ที่ใช้ `:latest` ได้ pull policy `Always` และพยายาม pull จาก registry
  ทั้งที่อิมเมจอยู่ใน node แล้ว ผลคือ `ErrImagePull`/`ImagePullBackOff`

### ปิดตอนเลิกงาน

```powershell
kind delete cluster --name order-tracker
docker compose down        # ห้ามใส่ -v (จะลบข้อมูลใน volume)
```

ลำดับนี้ (ลบคลัสเตอร์ก่อน `down`) มาจาก**ข้อสันนิษฐานที่ยังไม่ได้ทดสอบ**:
node ที่ยังต่ออยู่กับ `order-tracker_default` อาจทำให้ compose ลบเครือข่ายนี้ไม่ได้
ถ้าจะเก็บคลัสเตอร์ไว้ ให้ใช้ `docker network disconnect order-tracker_default order-tracker-control-plane` ก่อน `down` แทน

### ข้อจำกัดของขั้น 5 (Known limitations)

- **บริการข้อมูลอยู่นอกคลัสเตอร์:** MongoDB, Redis และ Kafka อยู่ใน compose และต้องต่อ node เข้าเครือข่ายของ compose ด้วยมือ (`docker network connect`)
  ถ้าลืม หรือเครือข่ายถูกสร้างใหม่ Pod จะแปลงชื่อ `kafka`/`mongo`/`redis` ไม่ได้
- **node เดียว replica เดียว ไม่มี HA:** ถ้า node หรือ Pod ล่ม ระบบหยุดจนกว่า Pod ใหม่จะพร้อม
- **เข้าถึงจาก Windows ผ่าน `kubectl port-forward` เท่านั้น:** ไม่มี Ingress หรือ LoadBalancer
  และยังไม่ได้ทดสอบเรียก Service `orders-api` จากใน Pod อื่น
- **ไม่มี metrics-server:** ยังไม่ได้วัดหน่วยความจำของ Pod ใน kind
  limit 35Mi (api) และ 33Mi (worker) มาจากค่าที่วัดใน compose × 4 ระหว่างทดสอบไม่เห็น `OOMKilled`
- **ไม่มี CPU limit โดยตั้งใจ:** Kubernetes บังคับ CPU limit ด้วยการ throttle ซึ่งอาจทำให้ probe timeout
  ข้อเสียคือ Pod ใช้ CPU ได้ไม่จำกัด
- **ไม่มี** `startupProbe`, HPA, PodDisruptionBudget และ NetworkPolicy
- **Secret เป็นแค่ base64 ไม่ใช่การเข้ารหัส:** ใครอ่าน Secret ใน namespace นี้ได้ ก็ถอดค่าได้ทันที (เจ้าของทดสอบกับ Secret ตัวอย่างสมมติ)
  Secret สร้างด้วยมือจากไฟล์ในเครื่อง ไม่มีการหมุนรหัส
- **อิมเมจโหลดเข้า node ด้วยมือ:** ไม่มี registry และไม่มี CI/CD แก้โค้ดแล้วต้อง build, save และ load ใหม่เอง
- **readiness ของ worker ขึ้นกับ MongoDB แต่ไม่ได้หยุดการ consume:** worker ไม่มี Service
  readiness ที่ล้มจึงแค่แสดง `READY 0/1` ส่วน loop ยังลองข้อความเดิมซ้ำตามนโยบายของขั้น 4
- **ข้อจำกัดของขั้น 4 ยังอยู่ครบ:** ไม่มี DLQ, ไม่มี reconciler และไม่มี transactional outbox (ดู Known limitations ด้านล่าง)
- **ยังไม่ได้ทดสอบ:**
  - ลำดับปิด kind ก่อน `docker compose down`
  - เวลาปิดแยกเป็นส่วนๆ (loop, `consumer.Close()`, HTTP, MongoDB)
  - เวลาที่ worker ได้รับ event แรกหลังเริ่มใหม่
  - replica ตัวที่ 4 ไม่ได้ partition (เขียนไว้ในคอมเมนต์ของ YAML แต่ไม่ได้ทดสอบ)
  - Service กระจายโหลดไปหลาย replica ของ api
  - การเรียก Service ClusterIP จากใน Pod
  - `OOMKilled`, CPU throttling และหน่วยความจำจริงของ Pod ใน kind
  - `port-forward` ไป worker (18081)

### ผลที่วัดได้ (เจ้าของรันเอง 2026-12-05 Asia/Bangkok)

ตัวเลขที่วัดครั้งเดียวระบุว่า "ตัวอย่างเดียว"

- **คลัสเตอร์:** kind v0.33.0, node เดียว `kindest/node:v1.37.0` ปักด้วย digest
  - หน่วยความจำของ node 591.4 MiB ทันทีหลังสร้าง (ยังไม่นิ่ง)
  - รวมกับบริการข้อมูลใน compose ประมาณ 1.36 GiB จาก 7.662 GiB ของ WSL VM (ตัวอย่างเดียว)
- **apply ครบ:** ConfigMap, Secret, Deployment+Service ของ api และ Deployment ของ worker
  - Pod ทั้งสองเป็น `1/1` และ `RESTARTS 0`
  - log ของ api มี `order cache enabled`, `order events enabled` และ `orders-api listening` ที่ `:8080`
  - log ของ worker มี `orders-worker started`
  - มี event `Readiness probe failed` แบบ connection refused ครั้งเดียวตอนเริ่ม
- **ครบวง:** `POST /orders` ได้ 201 และสถานะ `pending`
  - worker ประมวลผลที่ partition 2 offset 694 ภายในประมาณ 0.1 วินาที (`createdAt` 14:35:08.677, `updatedAt` 14:35:08.781)
  - GET ครั้งแรกได้ `X-Cache: MISS` และสถานะ `processed` ครั้งที่สองได้ `HIT`
- **ลบ Pod ของ api:** ได้ Pod ใหม่ชื่อใหม่ ใช้เวลาลบ 1.3 วินาที (ตัวอย่างเดียว) `port-forward` เดิมหลุดและต้องสั่งใหม่
- **readiness:** หยุด MongoDB แล้ว api และ worker เป็น `READY 0/1` และ `RESTARTS 0`
  - endpoint ของ api ใน EndpointSlice เป็น `ready=False`
  - `/healthz` ได้ 200 แต่ `/readyz` ได้ 503 `database is not reachable`
  - เปิด MongoDB กลับแล้วเป็น `1/1` และ `ready=True` โดย `RESTARTS` ยังเป็น 0
- **liveness:** แพตช์ path ชั่วคราวเป็น `/nope` (ไม่ได้ commit)
  - ภายใน 75 วินาทีได้ `RESTARTS=2` ใน Pod ชื่อเดิม
  - มี event `Liveness probe failed: ... 404` และ `failed liveness probe, will be restarted`
  - apply ไฟล์เดิมแล้ว ReplicaSet กลับเป็นแฮชเดิม
- **เวลาลบ Pod ของ worker 3 ครั้ง:** 8.2, 3.9 และ 3.9 วินาที รวมเวลาของ `kubectl` ด้วย
  - ต่ำกว่า grace period 30 วินาที (ใน compose วัดได้ 0.4–7.4 วินาที)
- **scale worker เป็น 3:** partition 0, 1, 2 แยกไปคนละ Pod
  - Kafka เห็น HOST ของทั้งสามตัวเป็น `172.18.0.5` ซึ่งคือ `order-tracker-control-plane` บนเครือข่ายของ compose
  - scale กลับเป็น 1 แล้ว partition ทั้งสามไปอยู่กับ consumer ตัวเดียวภายใน 15 วินาที และ LAG เป็น 0
- **ทดสอบให้พัง:**
  - `:latest` ได้ `ErrImagePull`/`ImagePullBackOff` (policy `Always`, docker.io ตอบ pull access denied)
  - worker ที่ไม่มี Secret ได้ log `MONGO_URI is required`, STATUS `Error` และ `RESTARTS` 3 ใน 51 วินาที
  - Service ที่ selector ไม่ตรงได้ ENDPOINTS เป็น `<unset>`
  - Secret ถอด base64 ได้ทันที

---

## Known limitations

- **Event อาจหาย และ order อาจค้าง `pending`:** API บันทึก MongoDB แล้วค่อยส่ง Kafka (สองขั้นตอน ไม่ใช่ transaction เดียว)
  ถ้าส่งไม่สำเร็จ หรือ process ดับระหว่างสองขั้นตอนนี้ ไม่มีตัวส่งซ้ำ (ดูนโยบายข้อ 4)
  ทางแก้ที่ยังไม่ได้ทำคือ transactional outbox + reconciler (ขั้น 4b ทำเมื่อเจ้าของสั่งเท่านั้น)
- **หลัง log "publish failed" ข้อความอาจถูกส่งทีหลังหรือไม่ก็ได้:** ในการทดสอบของเจ้าของ (2026-12-05 Asia/Bangkok) ไม่ถูกเขียนลง Kafka
  กลไกที่โค้ดของ kafka-go ยืนยันได้อยู่ในนโยบายข้อ 4 ต้องเปิดดู order จริงก่อนแก้ด้วยมือ
- **Kafka ล่มไม่มีอะไรเตือนนอกจาก log:** `/readyz` ไม่เช็ก Kafka (D5) POST ยังได้ 201 แต่ช้าลงเป็นประมาณ `KAFKA_TIMEOUT`
  วัดได้ 2.003–2.011s (Claude Code, 2026-12-04/05 Asia/Bangkok) และ 2.075s (เจ้าของ, 2026-12-05 Asia/Bangkok)
  ต่อ POST ตอน `docker compose stop kafka` และ order ใหม่ค้าง `pending`
- **ไม่มี idempotency key ฝั่ง client:** ถ้า client ส่ง `POST /orders` ซ้ำ (เช่น ลองใหม่หลัง timeout) จะได้ order ซ้ำ
- **ไม่มี DLQ (dead-letter queue):** event ที่ worker ประมวลผลไม่ได้ (JSON พัง, `schemaVersion` ไม่รู้จัก) ถูก log แล้วข้ามไป
  ข้อความยังอยู่ใน topic จนหมดอายุตาม retention ของ Kafka แต่ไม่มีที่พักแยกหรือเครื่องมือส่งซ้ำ
- **event ซ้ำได้ (at-least-once):** ทั้งจาก producer ที่ timeout แต่ข้อความอาจถูกเขียนไปแล้ว และจาก worker ที่ดับก่อน commit
  worker รับ event ซ้ำได้โดยไม่เปลี่ยนข้อมูล แต่ log จะมี `already processed`
- **MongoDB ล่มทำให้ worker หยุดทั้ง partition:** worker ลองข้อความเดิมซ้ำโดยไม่ข้าม เพื่อไม่ให้ order ค้าง
  ข้อความถัดไปใน partition เดียวกันจึงต้องรอจนกว่า MongoDB กลับมา
- **Kafka ไม่มีการยืนยันตัวตนและไม่เข้ารหัส (PLAINTEXT):** ผูกพอร์ตไว้ที่ `127.0.0.1` เท่านั้น
  โปรแกรมใดบนเครื่องนี้ก็ส่งหรืออ่าน event ได้
- **`kafka` ใช้ `mem_limit 1g`:** วัดครั้งแรก (limit 1536m) ได้ peak 542 MiB (walkthrough-4 ข้อ 4.10) เจ้าของจึงเลือก 1g เท่ากับ mongo
  เจ้าของวัดเอง 2026-12-05 Asia/Bangkok หลัง POST 1,000 ครั้ง ที่ limit 1g: kafka 420.3→523 MiB (`docker stats`) และ `memory.peak` 601 MiB
  ทุกบริการ `OOMKilled=false Restarts=0` ยังไม่ได้ทดสอบกับโหลดแบบพร้อมกันหลาย request
- **healthcheck ของ `kafka` เปิด JVM ใหม่ทุก 15 วินาที:** ใช้หน่วยความจำเพิ่มประมาณ 100–120 MiB ชั่วคราว นับรวมใน limit ของ `kafka`
- **เวลาปิด `orders-worker` แกว่ง:** เจ้าของวัดได้ 0.4–7.4 วินาที (2026-12-05 Asia/Bangkok) ทุกครั้ง `ExitCode=0`
  `consumer.Close()` (`cmd/orders-worker/main.go` บรรทัด 117) ไม่มี timeout ของเราครอบ และรอ fetch ที่ค้างได้นานถึง `MaxWait` ของ kafka-go (ค่าตั้งต้น 10s)
  ดูรายละเอียดใน `docs/answers/step-4.md` ข้อ 4.8
- **`orders-worker` ไม่มี healthcheck ใน compose:** เหตุผลเดียวกับ `orders-api` (distroless) ดูได้จาก `curl.exe http://127.0.0.1:8081/readyz`
- **รหัสผ่าน MongoDB มองเห็นได้ผ่าน `docker inspect`:** ขั้น 1 ส่งรหัสด้วย `docker run --env-file .env`
  ส่วนขั้น 2 ส่งผ่าน `environment:` ใน `compose.yaml` ทั้งสองแบบทำให้รหัสผ่านกลายเป็น environment variable ของ container
  (`MONGO_INITDB_ROOT_PASSWORD` ใน `mongo` และ `MONGO_URI` ใน `orders-api` และ `orders-worker`) ใครที่สั่ง `docker inspect` ได้จะเห็นรหัสผ่าน
  `docker compose config` ที่ไม่ใส่ `--quiet` พิมพ์ไฟล์ที่แทนค่า `${...}` แล้ว จึงน่าจะมีรหัสผ่านด้วย
  (เจ้าของห้ามรันแบบนี้ ข้อนี้จึงยังไม่ได้ทดสอบ)
  ขั้น 2 ดีขึ้นกว่าเดิมเพียงข้อเดียว: ค่าอื่นใน `.env` (เช่น `MONGO_TEST_URI`) ไม่เข้า container อีกแล้ว
  ทางที่ปลอดภัยกว่าคือ `MONGO_INITDB_ROOT_PASSWORD_FILE` (image รองรับ `_FILE` ตาม https://hub.docker.com/_/mongo หัวข้อ Docker Secrets)
  แต่ทางนั้นต้องใช้ไฟล์รหัสผ่านแยก ซึ่งขัดกับกติกาของโปรเจกต์ที่ให้เก็บรหัสผ่านใน `.env` เท่านั้น
- **รหัสผ่านใน compose ต้องไม่มีอักขระพิเศษของ URI:** `compose.yaml` นำรหัสผ่านไปต่อใน `MONGO_URI` ตรงๆ โดยไม่ percent-encode
  ถ้ารหัสมี `@ : / ? # [ ] %` API จะต่อฐานข้อมูลไม่ได้ ให้ใช้รหัสที่มีแค่ตัวอักษรกับตัวเลขแต่ยาว
- **เปลี่ยนรหัสผ่านหลังเริ่มครั้งแรกแล้วไม่มีผล:** image สร้างผู้ใช้ root เฉพาะตอน `/data/db` ว่าง
  ถ้าแก้รหัสใน `.env` ทีหลัง `orders-api` จะใช้รหัสใหม่ แต่ MongoDB ยังใช้รหัสเดิม ผลคือ auth fail
  ทางแก้ในตอนนี้คือ `docker compose down -v` ซึ่ง**ลบข้อมูลทั้งหมด**
- **รหัสผ่าน Redis มองเห็นได้:** `compose.yaml` ส่งรหัสเป็นอาร์กิวเมนต์ `--requirepass` ของ `redis-server`
  (อยู่ใน command line ของ container) เป็น `REDISCLI_AUTH` ใน env ของ `redis` และเป็น `REDIS_PASSWORD` ใน env ของ `orders-api` และ `orders-worker`
  ใครที่สั่ง `docker inspect` ได้จะเห็นรหัส เป็นข้อจำกัดแบบเดียวกับ MongoDB ด้านบน
  ใน Redis ผู้ที่ login แล้วยังอ่านรหัสได้ด้วย `CONFIG GET requirepass`
- **ค่าเก่าใน cache ค้างได้นานสูงสุด `CACHE_TTL`:** ขั้น 4 worker ลบ key หลังอัปเดต ทำให้ปัญหา**ลดลง แต่ยังไม่หมด**
  ยังมี race ระหว่าง API กับ worker และกรณีลบ key ไม่สำเร็จ ดูหัวข้อ "ช่องว่างของ cache เก่า"
- **Redis ล่มทำให้ GET ช้าลงประมาณ `REDIS_TIMEOUT`:** วัดได้ประมาณ 0.21s ต่อ GET ตอน `docker compose stop redis` (2026-12-02 Asia/Bangkok)
  ยังไม่มี circuit breaker ทุก request จึงรอ timeout ทุกครั้งจนกว่า Redis กลับมา
- **ไม่ cache 404 และไม่กัน cache stampede:** id ที่ไม่มีจริง และหลาย request ที่พลาด cache พร้อมกัน ไปถึง MongoDB ทุกครั้ง
- **ค่าของขั้น 3 ที่เลือกเอง ไม่ได้วัด:** `CACHE_TTL=30s`, `REDIS_TIMEOUT=200ms`, `maxmemory 64mb`, `mem_limit 128m` ของ redis
  ผลวัดครั้งแรก (1,000 order, GET 3,000 ครั้ง) อยู่ใน walkthrough-3 ข้อ 4.8 ยังไม่ได้ปรับค่าตามผลวัด
- **`orders-api` ไม่มี healthcheck ใน compose:** อิมเมจ distroless ไม่มี shell, curl หรือ wget
  `docker compose ps` จึงไม่แสดง `(healthy)` ของ api ให้ดู log หรือยิง `/healthz`, `/readyz` เอง (ใน kind ขั้น 5 ใช้ probe ของ Kubernetes แทน)
- **ข้อจำกัดของ Kubernetes (ขั้น 5):** ดูหัวข้อ "ข้อจำกัดของขั้น 5 (Known limitations)" ในส่วน Kubernetes ด้านบน
- **อิมเมจ distroless ปักด้วย digest:** distroless ไม่มีแท็กเวอร์ชัน อิมเมจจึงไม่ได้ security update เอง
  ต้องรัน `docker buildx imagetools inspect gcr.io/distroless/static-debian13:nonroot` แล้วอัปเดต digest ใน `Dockerfile` ด้วยมือ
- **memory limit ยังไม่ได้ทดสอบกับโหลดหนัก:**
  - `mongo` 1g เป็นค่าเริ่มที่เจ้าของเลือก ไม่ได้มาจากเอกสาร เจ้าของวัดเอง 2026-12-05 Asia/Bangkok หลัง POST 1,000 ครั้ง ได้ 319.2→468.4 MiB / 1GiB
  - `orders-api` 35m = 4 × 8.73 MiB และ `orders-worker` 33m = 4 × 8.227 MiB วัดหลัง `POST /orders` ทีละ request 1,000 ครั้ง (2026-12-04/05 Asia/Bangkok)
    ยังไม่ได้ทดสอบ request พร้อมกันหลายตัว
  - `kafka-init` 368m = 4 × 92 MiB (peak จาก cgroup `memory.peak`)
  - Go runtime ไม่ได้ตั้ง `GOMEMLIMIT` ถ้าใช้หน่วยความจำเกิน limit container จะถูก OOM kill
- **healthcheck ของ `mongo` เปิด `mongosh` ใหม่ทุก 10 วินาที:** ใช้ CPU/RAM เป็นระยะ และนับรวมใน limit ของ `mongo`
- **API ต่อ MongoDB ด้วยผู้ใช้ root:** ผู้ใช้ที่ image สร้างจาก `MONGO_INITDB_ROOT_*` มีสิทธิ์ superuser
  ควรสร้างผู้ใช้ที่มีสิทธิ์อ่าน/เขียนเฉพาะ database `orders` ให้แอปใช้แทน (ยังไม่ได้ทำ)
- **ไม่มีการยืนยันตัวตน (authentication) ของ API:** ใครเรียกพอร์ต 8080 ได้ก็สร้าง order ได้
- **405 ไม่ใช้รูปแบบ error กลาง:** body ของ 405 มาจาก `net/http` เป็นข้อความธรรมดา
- **ไม่มีการแสดงรายการ order (list) หรือการแบ่งหน้า (pagination):** ดูได้ทีละ id เท่านั้น
- **sku ไม่ได้ตรวจกับแคตตาล็อกสินค้า:** ราคาต่อหน่วยมาจาก client ระบบเชื่อตามที่ส่งมา
