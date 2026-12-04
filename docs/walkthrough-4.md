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
4. log `orders-worker stopped cleanly` (เวลาที่ใช้ วัดเองในข้อ 4.8)
   `consumer.Close()` รอให้ goroutine ที่อ่านแต่ละ partition จบก่อน (kafka-go `reader.go` บรรทัด 767)
   goroutine ที่ค้างอยู่ใน fetch แบบ long poll จะจบเมื่อ broker ตอบ หรือเมื่อครบ `MaxWait` (บรรทัด 1495–1497)
   เวลาปิดจึงไม่เท่ากันทุกครั้ง รายละเอียดอยู่ใน `docs/answers/step-4.md` ข้อ 4.8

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
ผลที่ควรเห็นอยู่ที่ `docs/answers/step-4.md` ให้เปิดหลังเขียนคำทำนายและรันเสร็จแล้ว

**README มีผลวัดของขั้นนี้อยู่แล้ว** (นโยบายข้อ 4, ตาราง compose, Known limitations)
ถ้าอยากทำนายเองจริงๆ ให้ทำนายก่อนเปิดส่วนนั้นของ README

**ก่อนเริ่ม:**
- ถ้า stack ของขั้น 3 ยังรันอยู่ ให้ `docker compose down` ก่อน และอย่าเปิด kind (RAM)
- เพิ่มบรรทัด `KAFKA_BROKERS=127.0.0.1:9092` ใน `.env` (ไม่ใช่รหัสผ่าน) แล้วบันทึกเป็น LF
- คำสั่ง CLI ของ Kafka ใช้ `env -u KAFKA_HEAP_OPTS` นำหน้าทุกครั้ง (เหตุผลอยู่ในหัวข้อ 3)

### 4.1 ตรวจไฟล์ และ build
```powershell
docker compose config --quiet      # ห้ามรันแบบไม่มี --quiet
docker compose build
```
**ทำนายก่อนรัน** (`config --quiet` แสดงอะไร? build ได้อิมเมจกี่ตัว ชื่อและแท็กอะไร?):

> _(เจ้าของเขียน)_

### 4.2 เปิดทั้งระบบ ตรวจ heap และ topic
```powershell
docker compose up -d --wait
docker compose ps -a --format "{{.Service}}: {{.Status}}"
docker compose exec kafka sh -c "ps -o args | grep -o -- '-Xm[xs][0-9]*[mMgG]'"
docker compose exec kafka env -u KAFKA_HEAP_OPTS /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:19092 --describe --topic orders.created
curl.exe -s http://127.0.0.1:8081/readyz
```
**ทำนายก่อนรัน** (STATUS ของ 6 บริการ บริการไหนไม่ใช่ `Up`? `-Xmx`/`-Xms` เป็นค่าอะไร? กี่ partition? `/readyz` ของ worker ตอบอะไร?):

> _(เจ้าของเขียน)_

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

**ทำนายก่อนรัน** (`status` เป็นอะไร? `updatedAt` ห่างจาก `createdAt` ประมาณเท่าไร: ms, วินาที, หรือ 3 วินาที? log มี field อะไรบ้าง?):

> _(เจ้าของเขียน)_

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
**ทำนายก่อนรัน** (`status` ก่อนและหลังเปิด worker? `LAG` ก่อนเปิด worker เป็นเท่าไร กี่ partition ที่ไม่ใช่ 0? คอลัมน์ `CONSUMER-ID` ก่อนและหลัง?):

> _(เจ้าของเขียน)_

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

**ทำนายก่อนรัน** (`NEW-OFFSET` เป็นเท่าไร? `outcome` ใน log เป็นค่าอะไร? `updatedAt` ก่อนและหลังเท่ากันไหม?):

> _(เจ้าของเขียน)_

### 4.6 ปิด Kafka: POST ยังได้ 201 ไหม
```powershell
docker compose stop kafka
1..3 | ForEach-Object { curl.exe -s -o NUL -w "code=%{http_code} time=%{time_total}s`n" -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body }
$id3 = (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id
docker compose logs --since 1m orders-api | Select-String "publish orders.created failed"
docker compose start kafka
Start-Sleep -Seconds 20
(curl.exe -s http://127.0.0.1:8080/orders/$id3 | ConvertFrom-Json).status
```
ตรวจทุก order ที่ log ว่า failed (รันหลังคำสั่งด้านบน):
```powershell
docker compose logs orders-api | Select-String "publish orders.created failed" | ForEach-Object { if ($_ -match '"orderId":"([0-9a-f]{24})"') { $s = (curl.exe -s http://127.0.0.1:8080/orders/$($Matches[1]) | ConvertFrom-Json).status; "$($Matches[1]) $s" } }
```
**ทำนายก่อนรัน** (`code` และ `time` ของ POST ตอน Kafka ปิด? log เขียน error อะไร? หลังเปิด Kafka ทุก order ที่ log ว่า failed จะเป็น `pending` ทั้งหมดไหม?):

> _(เจ้าของเขียน)_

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
**ทำนายก่อนรัน** (`X-Cache` และ `status` ของ GET ทั้ง 3 ครั้ง? `EXISTS` สองครั้งได้อะไร? ถ้า worker ไม่ลบ key GET สุดท้ายจะต่างไปอย่างไร?):

> _(เจ้าของเขียน)_

### 4.8 graceful shutdown ของ worker
```powershell
Measure-Command { docker compose stop orders-worker } | Select-Object TotalSeconds
docker compose logs --tail 3 orders-worker
docker compose start orders-worker
```
**ทำนายก่อนรัน** (ใช้เวลาประมาณเท่าไร ใกล้ `stop_grace_period` 15s หรือน้อยกว่ามาก? log บรรทัดสุดท้ายคืออะไร?):

> _(เจ้าของเขียน)_

### 4.9 go run จาก Windows (ตาราง listener)
หน้าต่างใหม่: โหลด `.env` เข้า session ด้วยวิธีในหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
docker compose stop orders-worker
go run ./cmd/orders-worker
```
หน้าต่างเดิม: POST ตามข้อ 4.3 แล้วดู log ในหน้าต่างใหม่
จากนั้นกด Ctrl+C ในหน้าต่างใหม่ แล้วสั่ง `docker compose start orders-worker`

**ทำนายก่อนรัน** (`kafkaBrokers` ใน log ตอนเริ่มเป็นค่าอะไร? ถ้าลบบรรทัด `PLAINTEXT_HOST://127.0.0.1:9092` ออกจาก `KAFKA_ADVERTISED_LISTENERS` worker บน Windows จะล้มที่จังหวะไหน?):

> _(เจ้าของเขียน)_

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

ตอนนี้ limit ของ kafka คือ `1g` (เจ้าของเลือกหลังวัดครั้งแรก) ให้จดค่าที่วัดได้ของคุณเองไว้ใต้คำทำนาย

**ทำนายก่อนรัน** (kafka ใช้หน่วยความจำมากกว่า heap 512 MiB ไหม? ค่าใน 15 ครั้งจะกระโดดเป็นช่วงๆ ไหม และเพราะอะไร? `memory.peak` ใกล้ 1g ไหม? api/worker เพิ่มขึ้นมากไหมหลัง 1,000 POST?):

> _(เจ้าของเขียน)_

### 4.11 เทสต์
```powershell
gofmt -l .
go vet ./...
go test ./...
```
integration test: โหลด `.env` ตามหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
go test -count=1 -v ./internal/mongorepo/ ./internal/rediscache/
```
**ทำนายก่อนรัน** (แพ็กเกจไหนได้ `ok` และแพ็กเกจไหนได้ `[no test files]`? ในเทสต์ 10 goroutine เรียก `MarkProcessed` พร้อมกัน จะมีกี่ตัวที่ได้ `true`?):

> _(เจ้าของเขียน)_

### 4.12 เก็บกวาด (ปล่อย RAM คืน)
```powershell
docker compose down
```
**ทำนายก่อนรัน** (หลัง `down` แล้ว `up` ใหม่ topic `orders.created` และ offset ของ group ยังอยู่ไหม? ถ้าใช้ `down -v` จะต่างอย่างไร?):

> _(เจ้าของเขียน)_

---

## 5) อ่านโค้ดแล้วตอบ

ตอบจากไฟล์ใน branch นี้และค่าที่วัดได้ในหัวข้อ 4 ช่องเฉลยอยู่ที่ `docs/answers/step-4.md` (เจ้าของเขียนเอง)

1. **Kafka ปิด:** ใน 4.6 POST แต่ละครั้งใช้เวลาเท่าไร และ order กลายเป็นสถานะอะไรหลังเปิด Kafka?
   ชี้ค่าใน `config.go` และบรรทัดใน `publisher.go` ที่กำหนดเวลานี้
   ถ้าเรียก POST ด้วย `curl.exe --max-time 1` ตอน Kafka ปิด client จะได้อะไร
   และ order นั้นถูกบันทึกใน MongoDB ไหม? (ดู `publishOrderCreated` ใน `orders.go`)
2. **event ซ้ำ:** ใน 4.5 `updatedAt` เปลี่ยนไหม และเพราะบรรทัดไหนใน `MarkProcessed` (`repo.go`)?
   ถ้าลบ `{Key: "status", Value: order.StatusPending}` ออกจาก filter แล้วรัน 4.5 ซ้ำ
   `updatedAt` จะเปลี่ยนไหม และ log จะมี `outcome` ค่าอะไรแทน? ไล่จาก `Handle` ใน `processor.go`
3. **commit offset:** `loop.go` เรียก `commit` ตอนไหน (ดู `ShouldCommit` ใน `processor.go`)?
   ทำไม `consumer.go` ใช้ `FetchMessage` แทน `ReadMessage`?
   ถ้าแก้ `handleUntilFinished` ให้ข้ามข้อความที่ได้ `Retry` ไปทำข้อความถัดไปใน partition เดียวกัน แล้ว commit ข้อความถัดไปสำเร็จ
   order ของข้อความที่ถูกข้ามจะเป็นอย่างไรหลัง worker restart?
4. **log "publish failed":** log `publish orders.created failed, order stays pending` บอกได้แค่ไหนว่า event หายหรือไม่?
   ไล่จาก `context.WithTimeout` และ `WriteMessages` ใน `publisher.go` ว่า error เกิดที่จังหวะไหน และข้อความยังถูกส่งทีหลังได้ในกรณีใด
   ถ้าคนแก้ด้วยมือโดยส่ง event ซ้ำให้ order ที่จริงๆ ถูกส่งไปแล้ว worker จะ log `outcome` อะไร และข้อมูลเสียหายไหม?
5. **stale cache:** การ `Delete` key ใน `invalidate` (`processor.go`) ปิดช่องว่าง stale cache ได้ทั้งหมดไหม?
   เรียงลำดับเหตุการณ์ระหว่าง `getOrder` (`orders.go`) กับ worker ที่ทำให้ GET ได้ `HIT` + `pending` ทั้งที่ MongoDB เป็น `processed` แล้ว
   ค่าเก่านี้ค้างได้นานสูงสุดเท่าไร (ชี้ค่าใน `config.go`)?
