# เฉลยขั้นที่ 4

> เปิดไฟล์นี้หลังจากเขียนคำทำนายและรันคำสั่งใน `docs/walkthrough-4.md` แล้ว

---

## ผลที่ควรเห็น (หัวข้อ 4 ของ walkthrough)

ผลด้านล่างมาจากการรันจริงของผมเมื่อ 2026-12-04/05 Asia/Bangkok (ช่วง 23:49 ของวันที่ 4 ถึง 00:05 ของวันที่ 5) ตัวเลขเวลาและ id ของคุณจะต่างกัน
ผมรันขั้นตอนเดียวกันจาก Git Bash และ PowerShell ไม่ได้รันคำสั่งใน walkthrough ทีละบรรทัด
ข้อที่เขียนว่า **ยังไม่ได้รัน** คือส่วนที่ผมไม่ได้ทดสอบเลย

### 4.1 config และ build
- `config --quiet` ไม่พิมพ์อะไร
- build ได้ 2 อิมเมจ: `order-tracker/orders-api:step4` และ `order-tracker/orders-worker:step4`

### 4.2 up, heap และ topic
- `kafka-init: Exited (0)` บริการอื่นเป็น `Up` โดย mongo, redis และ kafka มี `(healthy)`
  ส่วน orders-api และ orders-worker ไม่มี `(healthy)` เพราะไม่มี healthcheck (distroless)
- `-Xmx512m` และ `-Xms512m`
- `PartitionCount: 3` และ `ReplicationFactor: 1`
- `kafka-topics.sh` อาจพิมพ์ WARNING เรื่องชื่อ topic ที่มี `.` ซึ่งเป็นแค่คำเตือน
- `{"status":"ready"}`

### 4.3 ปกติ
- `"status":"processed"` และ `updatedAt` ช้ากว่า `createdAt` 29 ms
- log มี `"msg":"order processed"` พร้อม `partition`, `offset` และ `orderId`

### 4.4 ปิด worker
- ก่อนเปิด worker: `pending` และ `CONSUMER-ID` เป็น `-` (group ไม่มีสมาชิก)
- partition ที่ event ลงไปมี `LAG 1` ส่วนอีก 2 partition มี `LAG 0`
- หลังเปิด worker: `processed` ทุก partition มี `LAG 0` และ `CONSUMER-ID` ขึ้นต้นด้วย `orders-worker@`

### 4.5 event ซ้ำ
- `NEW-OFFSET` เป็น 0 ทุก partition
- log ทุกบรรทัดเป็น `"outcome":"already processed"`
- `updatedAt` ก่อนและหลังเท่ากัน

### 4.6 ปิด Kafka
- `code=201` ทุกครั้ง เวลาที่ Claude Code วัดได้คือ `2.009s`, `2.011s`, `2.003s`
  ส่วนเจ้าของวัดได้ `2.075s` (2026-12-05 Asia/Bangkok)
- log ระดับ ERROR `publish orders.created failed, order stays pending` พร้อม `orderId` และ `context deadline exceeded`
- `/readyz` ของ API ยังได้ 200 (เจ้าของตรวจ)
- worker log warn `Not Leader For Partition` ระหว่างที่ Kafka เริ่มใหม่ (การรันของ Claude Code)
- หลังเปิด Kafka ข้อความ**อาจถูกส่งทีหลังหรือไม่ก็ได้** ในการทดสอบของเจ้าของ ข้อความไม่ถูกเขียนลง Kafka:
  - order ยัง `pending` หลังรอเกิน 30 วินาที และ log ของ worker ไม่มี orderId นั้น
  - `LOG-END-OFFSET` เท่าเดิมก่อนและหลัง (373/296/340)
- การรันของ Claude Code: POST 4 ครั้ง ต่อมา 1 order เป็น `processed` **ยังไม่ได้ยืนยันกลไก**
- กลไกที่โค้ดของ kafka-go ยืนยันได้ อยู่ใน README นโยบายข้อ 4 (`writer.go` พร้อมเลขบรรทัด)
- คำสั่งตรวจทุก order ใน 4.6 จึงอาจแสดง `pending` อย่างเดียว หรือมี `processed` ปนได้

### 4.7 stale cache
- GET ครั้งที่ 1: `X-Cache: MISS` และ `pending`
- GET ครั้งที่ 2: `X-Cache: HIT` และ `pending`
- `EXISTS` ได้ `(integer) 1` ก่อน worker ทำงาน และ `(integer) 0` หลัง worker ทำงาน
- GET สุดท้าย: `X-Cache: MISS` และ `processed`
- ถ้า worker ไม่ลบ key จะได้ `HIT` + `pending` จนครบ `CACHE_TTL`
- ปัญหา stale cache **ลดลง** แต่ race ในหัวข้อ "ช่องว่างของ cache เก่า" ของ README ยังอยู่

### 4.8 graceful shutdown
- Claude Code: `docker compose stop` ใช้ 4.1s และ log `shutdown signal received` ห่างจาก `orders-worker stopped cleanly` ประมาณ 3.5s
- เจ้าของ (2026-12-05 Asia/Bangkok): `docker stop` ใช้ 0.4 / 5.0 / 6.9 / 7.3 / 7.4 วินาที และ Ctrl+C บน Windows 3.9 วินาที
  ทุกครั้ง `ExitCode=0` และมี log `stopped cleanly`
- ทุกครั้งไม่ถึง `stop_grace_period` 15s เวลาแกว่งมาก

**เวลาหมดไปกับอะไร (อ่านจากโค้ด ยังไม่ได้จับเวลาแยกแต่ละช่วง):**
- `cmd/orders-worker/main.go` บรรทัด 109–116: รอ loop จบ ซึ่งเร็ว เพราะ `FetchMessage` คืนค่าทันทีเมื่อ ctx ถูกยกเลิก
- บรรทัด 117: `consumer.Close()` ไม่มี timeout ของเราครอบ ช่วงนี้น่าจะกินเวลาส่วนใหญ่
- kafka-go `reader.go` บรรทัด 765–770: `Reader.Close` เรียก `cancel`, `stop` แล้ว `r.join.Wait()` และรอ `r.done`
- `r.join` นับ goroutine ที่อ่านแต่ละ partition (บรรทัด 1193–1196)
  goroutine นี้อาจค้างใน `conn.ReadBatchWith` ซึ่งตั้ง read deadline เป็น `MaxWait` (บรรทัด 1495–1497) และไม่ได้รับ ctx
  `MaxWait` ค่าตั้งต้น 10s (บรรทัด 656) และ `consumer.go` ไม่ได้ตั้งค่านี้
- `r.done` ปิดเมื่อ `Reader.run` จบ (บรรทัด 292–293) ซึ่งเรียก `cg.Close()` แล้วรอ consumer group ออก
  `consumergroup.go` บรรทัด 735–737 เรียก `leaveGroup` ซึ่งเปิด connection ใหม่ไปหา coordinator (บรรทัด 1215–1235)
- ข้อสรุป: เวลาแกว่งได้ตั้งแต่เกือบ 0 ถึงประมาณ `MaxWait` บวกเวลา `leaveGroup` ตรงกับ 0.4–7.4 วินาทีที่วัดได้
  แต่ยังไม่ได้จับเวลาแยกแต่ละช่วงเพื่อยืนยัน

### 4.9 go run จาก Windows
**ยังไม่ได้รันทั้งระบบ** เพราะต้องใช้ `MONGO_URI` จาก `.env` ซึ่งผมไม่อ่าน
ส่วนที่ตรวจแล้ว: โปรแกรมบน Windows ต่อ `127.0.0.1:9092` แล้วได้ broker `127.0.0.1:9092` และอ่าน event ได้

สิ่งที่ควรเห็นตามโค้ด (ยังไม่ได้รัน):
- log `orders-worker started` มี `"kafkaBrokers":["127.0.0.1:9092"]`
- หลัง POST มี `order processed`
- หลัง Ctrl+C มี `orders-worker stopped cleanly`

### 4.10 หน่วยความจำ
วัดตอน limit ของ kafka เป็น **1536m** (POST ทีละ request 1,000 ครั้งใน 13.9s, worker ประมวลผลครบ LAG 0)
ตารางด้านล่างวัดที่ 1536m ผลวัดที่ 1g ของเจ้าของอยู่ท้ายข้อนี้

| บริการ | ว่าง | หลัง 1,000 event | limit ตอนนี้ |
|---|---|---|---|
| kafka | 412.8 MiB | 434.8 MiB (ระหว่าง healthcheck ขึ้นไป ~534 MiB) | 1g |
| orders-api | 7.512 MiB | 8.73 MiB | 35m (= 4 × 8.73) |
| orders-worker | 5.754 MiB | 8.227 MiB | 33m (= 4 × 8.227) |
| mongo | 320.5 MiB | 321.9 MiB | 1g |
| redis | 13.68 MiB | 13.94 MiB | 128m |

- `memory.peak` ของ kafka = 568610816 bytes ≈ 542 MiB
- `OOMKilled=false Restarts=0` ทุกตัว
- `kafka-init` วัด peak จาก `memory.peak` ได้ 92 MiB และ 91 MiB (2 ครั้ง) จึงได้ limit 368m
- ค่าที่กระโดดขึ้นประมาณ 100 MiB เป็นช่วงๆ คือ healthcheck ที่เปิด JVM ใหม่ทุก 15s

healthcheck/CLI กับ heap:
- CLI ที่สืบทอด env ได้ `-Xmx512m -Xms512m` ส่วนแบบ `env -u` ได้ `-Xmx256M`
- หน่วยความจำที่เพิ่มขึ้นระหว่าง CLI รัน (สุ่มอ่านทุก 0.1s ซึ่งอาจพลาดค่าสูงสุดจริง):

| แบบ | รอบที่ 1 | รอบที่ 2 |
|---|---|---|
| สืบทอด | +120 MiB | +120 MiB |
| `env -u` | +100 MiB | +117 MiB |

**ผลวัดที่ limit `1g` (เจ้าของวัดเอง 2026-12-05 Asia/Bangkok หลัง POST 1,000 ครั้ง):**

| บริการ | ค่าที่วัดได้ |
|---|---|
| kafka | 420.3→523 MiB (`docker stats`), `memory.peak` 601 MiB |
| mongo | 319.2→468.4 MiB / 1GiB |
| orders-api | 8.77 / 35 MiB |
| orders-worker | 8.32 / 33 MiB |
| redis | 14.57 / 128 MiB |

ทุกบริการ `OOMKilled=false Restarts=0`

### 4.11 เทสต์
- `gofmt -l .` ไม่พิมพ์อะไร (หลัง merge PR #5 และรีเฟรชไฟล์ตามคำอธิบายใน PR)
- `go vet ./...` ไม่มี output
- `go test ./...` ได้ `ok` ใน config, events, httpapi, mongorepo, order, rediscache, worker
  ส่วน `cmd/orders-api`, `cmd/orders-worker`, `kafkabus` ได้ `[no test files]`
- integration test ได้ `--- PASS` ทั้ง 15 เทสต์ รวม `TestRepoMarkProcessedConcurrentCallsChangeOnce` และ `TestDeleteRemovesKey`
  ผมรันกับ container ชั่วคราวที่ไม่มี auth (พอร์ต 27117/16379 แล้วลบทิ้ง) เพราะผมไม่อ่าน `.env`
  **ยังไม่ได้รัน** กับ mongo/redis ของ compose ที่มีรหัสผ่าน
- `go test -race` ผ่าน 5 รอบ รันใน container `golang:1.27.4-trixie` เพราะเครื่องนี้ไม่มี gcc

### 4.12 เก็บกวาด
- `down` ลบ container และ network แต่ volume `kafka-data` และ `mongo-data` ยังอยู่
- ตามการตั้งค่า (`KAFKA_LOG_DIRS` อยู่ใน volume) topic และ offset ของ group ควรยังอยู่หลัง `up` ใหม่
  ผม `down`/`up` หลายครั้งระหว่างทำงาน แต่**ไม่ได้ตรวจ** offset ของ group หลัง `up` แบบตั้งใจ
- `down -v` ลบ volume ด้วย ทำให้ order และ event หายทั้งหมด

---

## เฉลย "อ่านโค้ดแล้วตอบ"

> **เจ้าของเขียนเอง** ผมไม่ได้กรอกส่วนนี้ ตามที่เจ้าของสั่ง (2026-12-05 Asia/Bangkok)

1.

   > _(เจ้าของเขียน)_

2.

   > _(เจ้าของเขียน)_

3.

   > _(เจ้าของเขียน)_

4.

   > _(เจ้าของเขียน)_

5.

   > _(เจ้าของเขียน)_
