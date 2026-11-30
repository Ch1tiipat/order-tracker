# เฉลยขั้นที่ 2

> เปิดไฟล์นี้หลังจากตอบคำถามและเขียนคำทำนายใน `docs/walkthrough-2.md` แล้ว

---

## ผลที่ควรเห็น (หัวข้อ 4 ของ walkthrough)

ตัวเลขด้านล่างมาจากการรันจริงของผมเมื่อ 2026-11-30 ของคุณอาจต่างเล็กน้อย

### 4.1 config และ build
- `docker compose config --quiet` ไม่แสดงอะไรเลยถ้าไฟล์ถูกและ `.env` ครบ (exit code 0)
  ถ้าตัวแปรขาด จะเห็นข้อความจาก `${VAR:?…}` เช่น `set MONGO_INITDB_ROOT_USERNAME in .env`
- อิมเมจ `order-tracker/orders-api:step2` ขนาด **30.7MB** ส่วน `golang:1.27.4-trixie` ใหญ่กว่าหลายเท่า
  เพราะ stage สุดท้ายไม่มี Go toolchain
- `User=65532:65532 Entrypoint=["/orders-api"]`

### 4.2 up
- `--wait` แสดง `Healthy` ของทั้งสองบริการ แล้วจึงคืน prompt
- `docker compose ps`:
  - `mongo` เป็น `Up … (healthy)`
  - `orders-api` เป็น `Up …` **ไม่มี** `(healthy)` เพราะเราไม่ได้ใส่ healthcheck ให้ (D2) ส่วน `--wait` ถือว่า running พอแล้ว
  - PORTS ขึ้นต้นด้วย `127.0.0.1:` ทั้งสองบริการ
- log ของ api: `{"level":"INFO","msg":"orders-api listening","addr":":8080"}`

### 4.3 request
| คำสั่ง | ผล |
|---|---|
| `/readyz` | `200` `{"status":"ready"}` |
| POST | `201` header `Location: /orders/<id>` body `{"id":"…","status":"pending"}` |
| GET id จริง | `200` เอกสารเต็ม `totalSatang: 70000` |
| `not-an-id` | `400` `invalid_id` |
| `000…0` (24 ตัว) | `404` `not_found` |

ผมทดสอบเพิ่มอีก 2 แบบ: ใส่ `totalSatang` มาด้วยได้ `400 invalid_body` และส่ง `Content-Type: text/plain` ได้ `415`

### 4.4 graceful shutdown
```
{"level":"INFO","msg":"shutdown signal received"}
{"level":"INFO","msg":"orders-api stopped cleanly"}
```
- คำสั่ง stop ใช้เวลาประมาณ **0.6 วินาที** ไม่ถึง 15 วินาที
- `stop_grace_period` เป็นแค่เวลารอ**สูงสุด** แอปจับ SIGTERM ได้และปิดเสร็จเอง Docker จึงไม่ต้องรอจนครบ
- `ExitCode=0`

### 4.5 mongosh
- `countDocuments()` ได้จำนวน order ทั้งหมด ของผมคือ 401 = 1 (จาก 4.3) + 200 + 200 (จากการวัด 2 รอบ)
- `totalSatang` แสดงเป็น `Long('70000')` เพราะ driver เก็บ `int64` เป็นชนิด long ของ BSON
  ส่วน `_id` แสดงเป็น `ObjectId('…')`
- ข้อนี้ผมยังไม่ได้รันในรูป `-p` แบบถามรหัส (ต้องพิมพ์โต้ตอบ) ที่รันจริงคือ login ด้วยตัวแปรใน container แล้วได้ role `root` ใน `admin`

### 4.6 หน่วยความจำ
- mongo ใช้ประมาณ 215–220 MiB มากกว่าขั้น 1 (185.9 MiB) ประมาณ 30 MiB
- สาเหตุที่**น่าจะเป็น** (ยังไม่ได้วัดแยก):
  - เปิด auth และมีผู้ใช้ root
  - มี collection `orders` และ index `_id`
  - healthcheck เปิด `mongosh` ทุก 10 วินาที
  - ขั้น 1 วัดตอนว่างจริง
- api ประมาณ 3 MiB ตอนว่าง และประมาณ 7.6 MiB หลังยิง 200 request
- `OOMKilled=false`

### 4.7 down แล้ว up
- `docker volume ls` ยังเห็น `order-tracker_mongo-data`
- GET id เดิมได้ `200` (ผมรันแล้ว ได้ 200) เพราะ `down` ไม่ลบ named volume ต้องใส่ `-v` จึงจะลบ

---

## อ่านโค้ดแล้วตอบ

**1. `env_file: .env` แทน `environment:`**
- `MONGO_URI` ใน `.env` คือ `…@127.0.0.1:27017/…` ใน container `127.0.0.1` คือตัว container `orders-api` เอง ซึ่งไม่มี MongoDB
- ผล:
  - `/healthz` → 200 (ไม่แตะฐานข้อมูล)
  - `/readyz` → 503 `not_ready`
  - `POST /orders` → 500 `internal` หลังรอประมาณ `DB_TIMEOUT`
- container ไม่ล้ม เพราะคอมเมนต์ใน `main.go`: *"Connect does not wait for MongoDB to answer. If MongoDB is down the API still starts, and /readyz reports 503…"*
  - ผมพิสูจน์พฤติกรรมเดียวกันในรอบ 2a: รันอิมเมจด้วย `MONGO_URI=mongodb://nowhere:27017` ได้ `healthz=200 readyz=503`
- ถ้าใส่ทั้ง `env_file` และ `environment` ค่าจาก `environment` ชนะ (เอกสาร container-spec)
  - API ยังต่อ `mongo` ได้
  - แต่ `MONGO_TEST_URI` และค่าอื่นใน `.env` จะหลุดเข้า container ซึ่งเป็นเหตุผลที่เราไม่ใช้ `env_file`

**2. ENTRYPOINT แบบ shell form**
- shell form คือ Docker รันคำสั่งผ่าน `/bin/sh -c` แต่ distroless ไม่มี `/bin/sh` (README ของ distroless: *"distroless images by default do not contain a shell"*)
  ผลคือ container เริ่มไม่ได้ ได้ error ว่าหา `/bin/sh` ไม่เจอ
- ถ้าอิมเมจมี shell: ตามเอกสาร Dockerfile reference ใน shell form ตัว `sh` จะเป็น PID 1 แทนแอป และแอปจะไม่ได้รับ SIGTERM
  - ไม่มี log `shutdown signal received`
  - Docker รอจนครบ `stop_grace_period` (15s) แล้วส่ง SIGKILL
  - request ที่ค้างอยู่ถูกตัด
  - **ผมไม่ได้ทดสอบข้อนี้จริง** ถ้าอยากเห็นเอง ลองทำเป็น break & fix ได้

**3. cache ของ Dockerfile**
- แก้ `orders.go` อย่างเดียว:
  - ใช้ cache: `FROM golang`, `WORKDIR`, `COPY go.mod go.sum`, `RUN go mod download`
  - รันใหม่: `COPY internal/` และทุกขั้นที่ตามหลัง (`go build`, `COPY --from=build` ใน stage สุดท้าย)
  - `COPY cmd/` ก็ใช้ cache เพราะอยู่ก่อน `COPY internal/` และไฟล์ไม่เปลี่ยน
- ถ้าใช้ `COPY . .` บรรทัดเดียว (แล้วตามด้วย `go mod download`):
  - แก้ไฟล์ `.go` ตัวไหนก็ทำให้ชั้นนั้นเปลี่ยน
  - `go mod download` จึงรันใหม่ทุกครั้ง build ช้าลงและโหลด dependency ซ้ำ

**4. healthcheck ไม่ใส่รหัสผ่าน**
- ที่ยัง healthy เพราะ `ping` ทำงานได้โดยไม่ login (ทดสอบแล้วได้ `{ ok: 1 }` exit 0)
- ถ้าเปลี่ยนเป็น `listDatabases`:
  1. ทุกรอบจะได้ `MongoServerError: Command listDatabases requires authentication` และ exit 1 (ทดสอบแล้ว)
  2. หลัง `start_period` 30s ล้มครบ `retries: 5` ครั้ง สถานะจะเป็น `unhealthy`
  3. `depends_on: condition: service_healthy` ทำให้ compose **ไม่เริ่ม** `orders-api` และ `up --wait` จบด้วย error ว่า dependency ไม่ healthy
  - ข้อความ error ที่แน่ชัดผมไม่ได้รันดู

**5. เปลี่ยนรหัสผ่านโดยไม่ `down -v`**
- compose เห็น environment เปลี่ยน จึงสร้าง container ใหม่ทั้ง `mongo` และ `orders-api` แต่ volume `mongo-data` ยังอยู่
- ฝั่ง `mongo`:
  - image ไม่สร้างผู้ใช้ใหม่เพราะ `/data/db` ไม่ว่าง (เอกสาร image)
  - ผู้ใช้ root ในฐานข้อมูลยังใช้**รหัสเดิม**
  - healthcheck ยังผ่านเพราะ `ping` ไม่ต้อง login จึงยัง `healthy`
- ฝั่ง `orders-api`:
  - `MONGO_URI` ประกอบจาก `.env` จึงได้**รหัสใหม่**
  - authentication ล้ม ทำให้ `/readyz` ได้ 503 และ `POST`/`GET /orders` ได้ 500
- สรุป: ค่าใหม่ไปถึง env ของทั้งสอง container แต่ไม่ไปถึงผู้ใช้ที่อยู่ในฐานข้อมูล
- ทางแก้: `down -v` (ข้อมูลหาย) หรือเปลี่ยนรหัสในฐานข้อมูลเองด้วย mongosh (ยังไม่ได้ทำในโปรเจกต์นี้)
- ส่วน "healthy แต่ API 503" ผมไม่ได้รันทดสอบ เป็นข้อสรุปจากโค้ดและผลของข้อ 4
