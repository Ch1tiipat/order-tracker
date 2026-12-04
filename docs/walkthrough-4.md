# Walkthrough ขั้นที่ 4: Kafka + orders-worker

ขั้นนี้ทำให้สัญญาข้อ 3–4 ใน README ทำงานจริง:
- `POST /orders` บันทึก MongoDB แล้วส่ง event `orders.created`
- `orders-worker` อ่าน event แล้วเปลี่ยน order จาก `pending` เป็น `processed` แบบรับ event ซ้ำได้ จากนั้นลบ key ใน Redis

ขอบเขตที่ไม่ได้ทำ: reconciler (4b), transactional outbox, DLQ, idempotency key ฝั่ง client (ดู Known limitations)
ข้อตัดสินใจทั้งหมดอยู่ใน `docs/decisions.md` (ขั้น 4 / D1–D10)

Branch: `step-4-kafka` แยกออกมาจาก `chore/gitattributes-go` (PR #5) จึงต้อง merge PR #5 ก่อน

---

## 1) ไฟล์ที่เปลี่ยนและหน้าที่

| ไฟล์ | ใหม่/แก้ | หน้าที่ |
|---|---|---|
| [`internal/events/ordercreated.go`](../internal/events/ordercreated.go) | ใหม่ | รูปแบบ event v1 และ topic `orders.created` ที่ API กับ worker ใช้ร่วมกัน decode แล้วปฏิเสธ `schemaVersion` ที่ไม่รู้จักและ id ที่ผิดรูปแบบ |
| [`internal/kafkabus/publisher.go`](../internal/kafkabus/publisher.go) | ใหม่ | ห่อ `kafka.Writer` ด้วย `Murmur2Balancer`, `RequireAll`, `BatchSize: 1` และ timeout |
| [`internal/kafkabus/consumer.go`](../internal/kafkabus/consumer.go) | ใหม่ | ห่อ `kafka.Reader` แบบ consumer group ใช้ `FetchMessage` และ `CommitMessages` ไม่ใช้ `ReadMessage` |
| [`internal/httpapi/router.go`](../internal/httpapi/router.go) | แก้ | เพิ่ม interface `EventPublisher` (nil = ปิด) และพารามิเตอร์ใหม่ของ `New` |
| [`internal/httpapi/orders.go`](../internal/httpapi/orders.go) | แก้ | `publishOrderCreated` ทำงานหลัง `repo.Create` ถ้าส่งไม่สำเร็จจะ log error แล้วยังตอบ 201 |
| [`internal/httpapi/publish_test.go`](../internal/httpapi/publish_test.go) | ใหม่ | เทสต์ 4 กรณีของการส่ง event รวมถึงกรณีที่ ctx ของ request ถูกยกเลิก |
| [`internal/mongorepo/repo.go`](../internal/mongorepo/repo.go) | แก้ | `MarkProcessed` (อัปเดตแบบมีเงื่อนไขในคำสั่งเดียว) และ `Exists` (ใช้แค่ทำ log) |
| [`internal/rediscache/cache.go`](../internal/rediscache/cache.go) | แก้ | `Delete` |
| [`internal/worker/processor.go`](../internal/worker/processor.go) | ใหม่ | ตัดสินว่าข้อความหนึ่งตัวได้ผลอะไร (`Outcome`) และ commit ได้หรือไม่ |
| [`internal/worker/loop.go`](../internal/worker/loop.go) | ใหม่ | วน fetch, handle, commit ถ้าล้มเหลวจะลองข้อความเดิมซ้ำโดยไม่ข้าม |
| [`internal/worker/health.go`](../internal/worker/health.go) | ใหม่ | `/healthz`, `/readyz` ของ worker (สำหรับ probe ในขั้น 5) |
| [`cmd/orders-worker/main.go`](../cmd/orders-worker/main.go) | ใหม่ | ประกอบทุกส่วนของ worker พร้อม graceful shutdown |
| [`cmd/orders-api/main.go`](../cmd/orders-api/main.go) | แก้ | สร้าง publisher เมื่อ `KAFKA_BROKERS` ไม่ว่าง และปิดหลัง `server.Shutdown` |
| [`internal/config/config.go`](../internal/config/config.go) | แก้ | `KAFKA_BROKERS`, `KAFKA_TIMEOUT`, `KAFKA_GROUP_ID`, `WORKER_HTTP_ADDR` |
| [`Dockerfile`](../Dockerfile) | แก้ | build สองไบนารี และมี final stage `worker` และ `api` |
| [`compose.yaml`](../compose.yaml) | แก้ | เพิ่ม `kafka`, `kafka-init`, `orders-worker` ปรับ env, `depends_on` และ `mem_limit` ของ `orders-api` |
| [`.env.example`](../.env.example) | แก้ | `KAFKA_BROKERS=127.0.0.1:9092` สำหรับ `go run` |
| `go.mod`, `go.sum` | แก้ | `github.com/segmentio/kafka-go v0.4.51` |
| [`README.md`](../README.md) | แก้ | สัญญาฝั่ง worker, config, compose, ตาราง listener และ Known limitations |
| [`docs/decisions.md`](decisions.md) | ใหม่ (ร่าง) | ขั้น 3 / F1, D4 และขั้น 4 / D1–D10 **ช่องเหตุผลรอเจ้าของเขียน** |
| unit test ใน `internal/worker`, `internal/events`, `internal/config` | ใหม่/แก้ | ใช้ของปลอมทั้งหมด ไม่ต่อ Kafka |
| integration test ใน `internal/mongorepo`, `internal/rediscache` | แก้ | `MarkProcessed` (รวมกรณี 10 goroutine พร้อมกัน), `Delete` |

---

## 2) Flow การทำงานตามลำดับ

### 2.1 ตอนเริ่ม orders-api
1. `config.Load` อ่าน `KAFKA_BROKERS` (คั่นด้วย `,`) และ `KAFKA_TIMEOUT` (ค่าตั้งต้น 2s)
2. ถ้า `KAFKA_BROKERS` ไม่ว่าง จะสร้าง `kafkabus.NewPublisher` ตอนนี้ยังไม่ต่อ Kafka แต่จะต่อตอนส่งครั้งแรก
   ถ้าว่าง จะ log warn `order events disabled` และ publisher เป็น nil
3. ตอนปิดโปรแกรม: `server.Shutdown` แล้วปิด publisher จากนั้นปิด Redis แล้ว MongoDB

### 2.2 `POST /orders`
1. ตรวจ body และสร้าง order แบบเดียวกับขั้น 1
2. `repo.Create` ถ้าไม่สำเร็จจะตอบ 500 และ**ไม่ส่ง event**
3. `publishOrderCreated`:
   - ใช้ `context.WithoutCancel` ทำให้ client ที่ตัดการเชื่อมต่อไม่ยกเลิกการส่ง
   - publisher ใส่ timeout `KAFKA_TIMEOUT` ให้เอง
   - ส่ง key = id และ value = JSON ตามสัญญา
   - ถ้าไม่สำเร็จ จะ log ระดับ ERROR `publish orders.created failed, order stays pending` พร้อม `orderId`
4. ตอบ 201 ไม่ว่าข้อ 3 จะสำเร็จหรือไม่

### 2.3 ตอนเริ่ม orders-worker
1. `config.Load` ถ้า `KAFKA_BROKERS` ว่างจะหยุดพร้อม error เพราะ worker ไม่มีงานอื่นนอกจาก Kafka
2. สร้าง client ของ MongoDB, Redis (ถ้าตั้ง `REDIS_ADDR`) และ `kafkabus.NewConsumer` (group `orders-worker`)
3. เปิด health server ที่ `:8081`
4. `loop.Run(ctx)` เริ่มทำงานใน goroutine

### 2.4 ข้อความหนึ่งข้อความ
1. `FetchMessage` ได้ข้อความแต่ยังไม่ commit
2. `Processor.Handle`:
   - `DecodeOrderCreated` ถ้าไม่ผ่าน ผลคือ `Skipped` (log error)
   - `MarkProcessed` คือ `UpdateOne({_id, status:"pending"}, {$set: status, updatedAt})`
     - error: ผลคือ `Retry`
     - เปลี่ยนได้: ผลคือ `Processed`
     - ไม่เปลี่ยน: เรียก `Exists` เพื่อเลือกผลระหว่าง `AlreadyProcessed`, `NotFound` และ `NotPending`
   - `cache.Delete` ทำทุกครั้งที่ไม่ใช่ `Skipped` และ `Retry` ถ้าล้มเหลวแค่ log warn
3. ถ้าผลเป็น `Retry`: รอ 200ms, 400ms, … จนถึงสูงสุด 5s แล้วลอง**ข้อความเดิม**ใหม่ โดยไม่ fetch ข้อความต่อไป
4. ผลอื่นทั้งหมด: `CommitMessage` ถ้าล้มเหลวแค่ log error แล้วทำต่อ

### 2.5 ข้อความซ้ำ และ worker ดับก่อน commit
- worker ดับหลังข้อ 2 แต่ก่อนข้อ 4: offset ยังไม่ถูก commit Kafka จึงส่งข้อความเดิมให้ worker ตัวถัดไป
- ครั้งที่สอง `MarkProcessed` ไม่ match เพราะสถานะไม่ใช่ `pending` แล้ว ผลคือ `AlreadyProcessed` แล้ว commit
- ข้อมูลใน MongoDB จึงเปลี่ยนครั้งเดียว (พิสูจน์ด้วย `TestRepoMarkProcessedConcurrentCallsChangeOnce` และข้อ 4.5)

### 2.6 Graceful shutdown ของ worker
1. ได้ SIGTERM (`docker compose stop`) แล้ว ctx ถูกยกเลิก
2. `FetchMessage` คืนค่าทันที และ loop จบ
   - ข้อความที่กำลังทำอยู่ใช้ `WithoutCancel` จึงทำต่อจนจบและ commit ได้
   - ถ้าข้อความนั้นอยู่ระหว่างรอ retry จะออกโดยไม่ commit
3. `consumer.Close()` แล้ว `healthServer.Shutdown` แล้วปิด Redis แล้ว `Disconnect` MongoDB
4. log `orders-worker stopped cleanly` วัดได้ประมาณ 3.6s จาก `shutdown signal received` (ข้อ 4.8)
   ส่วนใหญ่เป็นเวลาที่ `consumer.Close()` ใช้ ผมยังไม่ได้ตรวจในโค้ดของ kafka-go ว่าช่วงนั้นทำอะไร

### 2.7 `docker compose up -d --wait`
1. `mongo`, `redis` และ `kafka` เริ่มพร้อมกัน
2. `kafka` ผ่าน healthcheck (`kafka-broker-api-versions.sh` ซึ่งถาม broker จริง)
3. `kafka-init` สร้าง topic (`--if-not-exists`, 3 partition) แล้วจบด้วย exit 0
4. `orders-api` และ `orders-worker` เริ่ม เพราะ `depends_on: kafka-init: service_completed_successfully` และ mongo healthy แล้ว

### 2.8 ตาราง listener: ใครใช้ address ไหน

| client | รันที่ไหน | ต่อที่ | broker ตอบกลับ |
|---|---|---|---|
| `go run` บน Windows | host | `127.0.0.1:9092` (`.env`) | `127.0.0.1:9092` (`PLAINTEXT_HOST`) |
| container api/worker | เครือข่ายของ compose | `kafka:19092` (`compose.yaml`) | `kafka:19092` (`PLAINTEXT`) |
| `docker compose exec kafka …` | ใน container kafka | `kafka:19092` | `kafka:19092` |
| controller | ใน container kafka | – | `kafka:29093` (ไม่ publish) |

client ต่อสองจังหวะ: ต่อ bootstrap ก่อน แล้วไปต่อตาม advertised address ที่ broker ตอบกลับ
ถ้า advertise แค่ `kafka:19092` โปรแกรมบน Windows จะผ่านจังหวะแรก แต่ล้มที่จังหวะที่สอง

---

## 3) บรรทัดสำคัญพร้อมคำอธิบาย

**`internal/mongorepo/repo.go:107-121` อัปเดตแบบมีเงื่อนไข**
```go
filter := bson.D{
    {Key: "_id", Value: objectID},
    {Key: "status", Value: order.StatusPending},
}
...
return result.ModifiedCount == 1, nil
```
- การเช็ก "ยัง pending ไหม" อยู่ใน filter ของคำสั่งเดียวกับการเขียน
- MongoDB เขียนเอกสารเดียวแบบ atomic ทำให้สอง worker เปลี่ยน order เดียวกันพร้อมกันไม่ได้
- ถ้าลบเงื่อนไข `status` ออก: event ซ้ำจะเขียน `updatedAt` ทับทุกครั้ง ข้อ 4.5 จะเห็น `updatedAt` เปลี่ยน และ order ที่สถานะอื่นจะถูกเปลี่ยนกลับเป็น processed ได้
- ถ้าเขียนแบบ `Get` แล้วค่อย `Update`: จะมีช่วงเวลาระหว่างสองคำสั่งที่อีก worker แทรกเข้ามาได้

**`internal/kafkabus/consumer.go:42` และ `internal/worker/loop.go:74` ใช้ `FetchMessage` แล้ว commit เอง**
- `ReadMessage` ของ kafka-go commit ให้ทันทีเมื่อใช้ GroupID ซึ่งเกิดก่อนประมวลผล
- ถ้า worker ดับหลังจุดนั้น event จะหาย เพราะ Kafka ถือว่าอ่านแล้ว
- `CommitInterval: 0` (บรรทัด 30) ทำให้ commit แบบรอผล จึงรู้ได้ว่า commit สำเร็จหรือไม่

**`internal/worker/loop.go:82-97` ลองข้อความเดิมซ้ำโดยไม่ข้าม**
```go
outcome, err := l.processor.Handle(context.WithoutCancel(ctx), msg)
if outcome.ShouldCommit() {
    return true
}
```
- Kafka เก็บ offset เดียวต่อ partition การ commit offset 5 จึงนับว่า 0–4 ทำเสร็จแล้วด้วย
- ถ้า loop ข้ามข้อความที่ล้มเหลวไปทำข้อความถัดไปแล้ว commit, order ของข้อความที่ล้มเหลวจะค้าง `pending` ตลอดไป
- ถ้าลบ `WithoutCancel` ออก: ตอน shutdown การเรียก MongoDB ที่ทำอยู่จะถูกยกเลิกทันที ข้อความนั้นได้ `Retry` แล้วไม่ commit
  ไม่เสียหาย (ได้ข้อความเดิมอีกครั้ง) แต่ทำงานซ้ำโดยไม่จำเป็น

**`internal/httpapi/orders.go:95` ใช้ `context.WithoutCancel(requestCtx)`**
- ctx ของ request ถูกยกเลิกเมื่อ client ตัดการเชื่อมต่อ
- ถ้าส่ง `r.Context()` ตรงๆ order ที่บันทึกแล้วอาจไม่มี event
- เทสต์ `TestCreateOrderPublishIgnoresRequestCancellation` จะล้มถ้าลบ `WithoutCancel` ออก

**`internal/kafkabus/publisher.go:34-40` ค่าที่ต้องตั้งเอง เพราะค่าตั้งต้นไม่ตรงสัญญา**
- `Balancer: &kafka.Murmur2Balancer{}`: ค่าตั้งต้นคือ round-robin ซึ่งทำให้ key เดียวกันไปคนละ partition
- `RequiredAcks: kafka.RequireAll`: ค่าตั้งต้นคือ `RequireNone` ซึ่งรายงานว่าสำเร็จโดยไม่รอ broker
- `BatchSize: 1`: ค่าตั้งต้นรอ 100 ข้อความ หรือรอ `BatchTimeout` 1s ใน spike วัดได้ 2–42 ms ต่อการส่ง 1 ครั้งเมื่อตั้ง `BatchSize: 1`

**`compose.yaml:88` advertised listeners**
```yaml
KAFKA_ADVERTISED_LISTENERS: PLAINTEXT_HOST://127.0.0.1:9092,PLAINTEXT://kafka:19092
```
- ดูตาราง 2.8
- ตัวอย่างทางการใช้ `localhost` แต่เราใช้ `127.0.0.1` ให้ตรงกับพอร์ตที่ publish

**`compose.yaml:91` `KAFKA_CONTROLLER_QUORUM_VOTERS: 1@kafka:29093`**
- ตัวอย่างทางการใช้ `broker` ซึ่งเป็นชื่อ service ของตัวอย่าง เราจึงเปลี่ยนเป็น `kafka` ซึ่งเป็นชื่อ service ของเรา

**`compose.yaml:109` และ `125` heap และ healthcheck**
- `KAFKA_HEAP_OPTS: -Xmx512m -Xms512m`: `kafka-server-start.sh` ใช้ค่าตั้งต้น 1G เฉพาะเมื่อตัวแปรนี้ว่าง
- CLI ทุกตัวใน container เดียวกันสืบทอดค่านี้ด้วย (`kafka-run-class.sh` บรรทัด 278)
- healthcheck จึงขึ้นต้นด้วย `env -u KAFKA_HEAP_OPTS` ทำให้ใช้ค่าตั้งต้นของ script คือ `-Xmx256M`

**`compose.yaml:190` และ `220` `condition: service_completed_successfully`**
- api และ worker เริ่มหลังจาก topic ถูกสร้างแล้วเท่านั้น
- ถ้าลบเงื่อนไขนี้ (เปลี่ยนเป็น `service_started`): POST แรกๆ อาจได้ log error เพราะ topic ยังไม่มี และ auto-create ถูกปิดไว้

---

## 4) คำสั่งที่เจ้าของต้องรันเอง และผลที่ควรเห็น

ทุกคำสั่งรันใน **PowerShell 5.1** ที่ `D:\order-tracker` บน branch `step-4-kafka`
ผลที่ควรเห็นมาจากการรันของผมเมื่อ 2026-12-04 ค่า id และเวลาจะต่างกันได้

**ก่อนเริ่ม:**
- ถ้า stack ของขั้น 3 ยังรันอยู่ ให้ `docker compose down` ก่อน และอย่าเปิด kind (RAM)
- เพิ่มบรรทัด `KAFKA_BROKERS=127.0.0.1:9092` ใน `.env` (ไม่ใช่รหัสผ่าน) แล้วบันทึกเป็น LF
- คำสั่ง CLI ของ Kafka ใช้ `env -u KAFKA_HEAP_OPTS` นำหน้าทุกครั้ง (เหตุผลอยู่ในหัวข้อ 3)

### 4.1 ตรวจไฟล์ และ build
```powershell
docker compose config --quiet
docker compose build
```
ผลที่ควรเห็น: `config` ไม่พิมพ์อะไร และ build ได้ 2 อิมเมจคือ `order-tracker/orders-api:step4` และ `order-tracker/orders-worker:step4`

### 4.2 เปิดทั้งระบบ ตรวจ heap และ topic
```powershell
docker compose up -d --wait
docker compose ps -a --format "{{.Service}}: {{.Status}}"
docker compose exec kafka sh -c "ps -o args | grep -o -- '-Xm[xs][0-9]*[mMgG]'"
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:19092 --describe --topic orders.created
curl.exe -s http://127.0.0.1:8081/readyz
```
ผลที่ควรเห็น:
- `kafka-init: Exited (0)` บริการอื่นเป็น `Up` (mongo, redis, kafka มี `(healthy)`)
- `-Xmx512m` และ `-Xms512m`
- `PartitionCount: 3 ReplicationFactor: 1`
- `{"status":"ready"}`

`kafka-topics.sh` อาจพิมพ์ WARNING เรื่องชื่อ topic ที่มี `.` ซึ่งเป็นแค่คำเตือน

### 4.3 ปกติ: POST แล้วได้ processed
```powershell
$body = '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":2,\"unitPriceSatang\":35000}]}'
$id = (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id
$id
Start-Sleep -Seconds 3
curl.exe -s http://127.0.0.1:8080/orders/$id
docker compose logs --since 1m orders-worker | Select-String "order processed"
```
`$id` ในบรรทัดที่ 3–5 มาจากบรรทัด `$id = ...`

ผลที่ควรเห็น:
- `"status":"processed"` และ `updatedAt` ช้ากว่า `createdAt` ไม่กี่สิบ ms (ผมได้ 29 ms)
- log มี `"msg":"order processed"` พร้อม `partition`, `offset` และ `orderId`

### 4.4 ปิด worker: order ค้าง pending แล้วกลับมาทำต่อ
```powershell
docker compose stop orders-worker
$id2 = (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id
(curl.exe -s http://127.0.0.1:8080/orders/$id2 | ConvertFrom-Json).status
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kafka:19092 --describe --group orders-worker
docker compose start orders-worker
Start-Sleep -Seconds 5
(curl.exe -s http://127.0.0.1:8080/orders/$id2 | ConvertFrom-Json).status
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kafka:19092 --describe --group orders-worker
```
ผลที่ควรเห็น:
- ก่อนเปิด worker: `pending` และ group ไม่มีสมาชิก (`CONSUMER-ID` เป็น `-`)
- partition ที่ event ลงไปมี `LAG 1`
- หลังเปิด worker: `processed` ทุก partition มี `LAG 0` และ `CONSUMER-ID` ขึ้นต้นด้วย `orders-worker@`

### 4.5 event ซ้ำ: อ่านทุก event ใหม่ตั้งแต่ต้น
```powershell
(curl.exe -s http://127.0.0.1:8080/orders/$id | ConvertFrom-Json).updatedAt
docker compose stop orders-worker
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kafka:19092 --group orders-worker --topic orders.created --reset-offsets --to-earliest --execute
docker compose start orders-worker
Start-Sleep -Seconds 5
docker compose logs --since 30s orders-worker | Select-String "outcome"
(curl.exe -s http://127.0.0.1:8080/orders/$id | ConvertFrom-Json).updatedAt
```
`--reset-offsets` ใช้ได้เฉพาะตอน group ไม่มีสมาชิก จึงต้องหยุด worker ก่อน

ผลที่ควรเห็น:
- `NEW-OFFSET` เป็น 0 ทุก partition
- log ทุกบรรทัดเป็น `"outcome":"already processed"`
- `updatedAt` ก่อนและหลังเท่ากัน

### 4.6 ปิด Kafka: ได้ 201 และ order ค้าง pending
```powershell
docker compose stop kafka
1..3 | ForEach-Object { curl.exe -s -o NUL -w "code=%{http_code} time=%{time_total}s`n" -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body }
$id3 = (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id
docker compose logs --since 1m orders-api | Select-String "publish orders.created failed"
docker compose start kafka
Start-Sleep -Seconds 20
(curl.exe -s http://127.0.0.1:8080/orders/$id3 | ConvertFrom-Json).status
```
ผลที่ควรเห็น:
- `code=201` ทุกครั้ง เวลาที่ผมวัดได้คือ `2.009s`, `2.011s`, `2.003s`
  เวลาจริงขึ้นกับว่า kafka-go รู้ตัวเร็วแค่ไหนว่าต่อไม่ได้ ให้วัดเองแล้วจดไว้
- log ระดับ ERROR พร้อม `orderId` และ `context deadline exceeded`
- หลังเปิด Kafka: `$id3` ยังเป็น `pending` ตามนโยบายข้อ 4 เพราะไม่มีอะไรส่ง event ซ้ำ

**สิ่งที่ผมเจอ:** ในการทดสอบของผม 1 ใน 4 order ที่ log ว่า "failed" กลายเป็น `processed` ทีหลัง
เพราะ kafka-go ส่งข้อความนั้นไปหลัง Kafka กลับมา ตรงกับเอกสารที่เขียนว่า "no guarantees made on whether messages were written"
ตรวจทุก order ที่ log ว่า failed ได้ด้วยคำสั่งนี้:
```powershell
docker compose logs orders-api | Select-String "publish orders.created failed" | ForEach-Object { if ($_ -match '"orderId":"([0-9a-f]{24})"') { $s = (curl.exe -s http://127.0.0.1:8080/orders/$($Matches[1]) | ConvertFrom-Json).status; "$($Matches[1]) $s" } }
```

### 4.7 stale cache หลัง worker อัปเดต
```powershell
docker compose stop orders-worker
$id4 = (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id
curl.exe -s -i http://127.0.0.1:8080/orders/$id4
curl.exe -s -i http://127.0.0.1:8080/orders/$id4
docker compose exec redis redis-cli EXISTS order:v1:$id4
docker compose start orders-worker
Start-Sleep -Seconds 5
docker compose exec redis redis-cli EXISTS order:v1:$id4
curl.exe -s -i http://127.0.0.1:8080/orders/$id4
```
ผลที่ควรเห็น:
- GET สองครั้งแรกได้ `X-Cache: MISS` แล้ว `HIT` ทั้งคู่เป็น `pending`
- `EXISTS` ได้ `(integer) 1` ก่อน worker ทำงาน และ `(integer) 0` หลัง worker ทำงาน
- GET สุดท้ายได้ `X-Cache: MISS` และ `processed` (ถ้า worker ไม่ลบ key จะได้ `HIT` + `pending` ไปจนครบ `CACHE_TTL`)
- นี่คือปัญหา stale cache ที่ **ลดลง** แต่ race ในหัวข้อ "ช่องว่างของ cache เก่า" ของ README ยังอยู่

### 4.8 graceful shutdown ของ worker
```powershell
Measure-Command { docker compose stop orders-worker } | Select-Object TotalSeconds
docker compose logs --tail 3 orders-worker
docker compose start orders-worker
```
ผลที่ควรเห็น:
- ใช้เวลาไม่ถึง 15s (ผมได้ 4.1s)
- log มี `shutdown signal received` ตามด้วย `orders-worker stopped cleanly`

### 4.9 go run จาก Windows (ตาราง listener)
หน้าต่างใหม่: โหลด `.env` เข้า session ด้วยวิธีในหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
docker compose stop orders-worker
go run ./cmd/orders-worker
```
หน้าต่างเดิม: POST ตามข้อ 4.3 แล้วดู log ในหน้าต่างใหม่
จากนั้นกด Ctrl+C ในหน้าต่างใหม่ แล้วสั่ง `docker compose start orders-worker`

ผลที่ควรเห็น:
- log `orders-worker started` มี `"kafkaBrokers":["127.0.0.1:9092"]`
- หลัง POST มี `order processed`
- หลัง Ctrl+C มี `orders-worker stopped cleanly`

ผมตรวจได้แค่ส่วนของ Kafka จาก Windows (ต่อ `127.0.0.1:9092`, ได้ broker `127.0.0.1:9092` และอ่าน event ได้)
ส่วน `go run` ของ worker ทั้งตัวต้องใช้ `MONGO_URI` จาก `.env` ซึ่งผมไม่อ่าน ข้อนี้จึง**ยังไม่ได้รันทั้งระบบ**

### 4.10 วัดหน่วยความจำ
```powershell
docker stats --no-stream --format "{{.Name}} {{.MemUsage}}"
$ids = 1..1000 | ForEach-Object { (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id }
docker stats --no-stream --format "{{.Name}} {{.MemUsage}}"
1..15 | ForEach-Object { (docker stats --no-stream --format "{{.MemUsage}}" order-tracker-kafka-1); Start-Sleep -Milliseconds 500 }
docker compose exec kafka cat /sys/fs/cgroup/memory.peak
foreach ($c in "order-tracker-kafka-1","order-tracker-orders-api-1","order-tracker-orders-worker-1") { docker inspect $c --format "$c OOMKilled={{.State.OOMKilled}} Restarts={{.RestartCount}}" }
```
**อย่ารัน `docker inspect` แบบไม่ใส่ `--format`** เพราะจะพิมพ์รหัสผ่านใน env

ค่าที่ผมวัดได้ (2026-12-04, POST ทีละ request 1,000 ครั้งใน 13.9s, worker ประมวลผลครบ LAG 0):

| บริการ | ว่าง | หลัง 1,000 event | limit |
|---|---|---|---|
| kafka | 412.8 MiB | 434.8 MiB (ระหว่าง healthcheck ขึ้นไป ~534 MiB) | 1536m ตอนวัด (ตอนนี้ 1g) |
| orders-api | 7.512 MiB | 8.73 MiB | 35m (= 4 × 8.73) |
| orders-worker | 5.754 MiB | 8.227 MiB | 33m (= 4 × 8.227) |
| mongo | 320.5 MiB | 321.9 MiB | 1g |
| redis | 13.68 MiB | 13.94 MiB | 128m |

- `memory.peak` ของ kafka = 568610816 bytes ≈ 542 MiB
- `OOMKilled=false Restarts=0` ทุกตัว
- `kafka-init` วัด peak จาก `memory.peak` ได้ 92 MiB และ 91 MiB (2 ครั้ง) จึงได้ limit 368m

**healthcheck/CLI กับ heap (เงื่อนไขข้อ 2 ของเจ้าของ):**
- CLI ที่สืบทอด env ได้ `-Xmx512m -Xms512m` จริง ส่วนแบบ `env -u` ได้ `-Xmx256M`
- หน่วยความจำของ container ที่เพิ่มขึ้นระหว่าง CLI รัน (สุ่มอ่านทุก 0.1s):

| แบบ | รอบที่ 1 | รอบที่ 2 |
|---|---|---|
| สืบทอด | +120 MiB | +120 MiB |
| `env -u` | +100 MiB | +117 MiB |

- JVM สั้นๆ ไม่ได้ใช้ heap ที่จองไว้ (`-Xms`) ทั้งหมด แต่ใช้ `env -u` ไว้ก่อนเพื่อตัดความเสี่ยง
- การสุ่มอ่านทุก 0.1s อาจพลาดค่าสูงสุดจริงได้

**limit ของ kafka:** ตารางนี้วัดตอน limit เป็น 1536m หลังวัดเจ้าของเลือก `1g` (เท่ากับ mongo)
ให้รันคำสั่งข้อนี้ซ้ำด้วย limit 1g แล้วดูว่า `docker stats` แสดง `/ 1GiB` และ `OOMKilled=false Restarts=0`

### 4.11 เทสต์
```powershell
gofmt -l .
go vet ./...
go test ./...
```
ผลที่ควรเห็น: `gofmt` ไม่พิมพ์อะไร (หลัง merge PR #5 และรีเฟรชไฟล์ตามคำอธิบายใน PR) และ `go test` ได้ `ok` ทุกแพ็กเกจที่มีเทสต์

integration test: โหลด `.env` ตามหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
go test -count=1 -v ./internal/mongorepo/ ./internal/rediscache/
```
ผลที่ควรเห็น: มี `--- PASS: TestRepoMarkProcessedConcurrentCallsChangeOnce` และ `--- PASS: TestDeleteRemovesKey` รวมอยู่ด้วย

ผมรัน integration test กับ container ชั่วคราว (`mongo`/`redis` อิมเมจเดียวกัน ไม่มี auth, ผูก 127.0.0.1 พอร์ต 27117/16379 แล้วลบทิ้งทันที)
เพราะผมไม่อ่าน `.env` ผลคือผ่านทั้ง 15 เทสต์
`go test -race` รันใน container `golang:1.27.4-trixie` เพราะเครื่องนี้ไม่มี gcc ผลคือผ่าน 5 รอบ

### 4.12 เก็บกวาด (ปล่อย RAM คืน)
```powershell
docker compose down
```
ข้อมูลของ mongo และ kafka ยังอยู่ใน volume ถ้าจะลบด้วยให้ใช้ `docker compose down -v` ซึ่ง**ลบทั้ง order และ event**
