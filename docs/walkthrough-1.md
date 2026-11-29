# Walkthrough ขั้นที่ 1: Go + MongoDB REST API

branch: `step-1-api` · commit แยกตามรอบ 1a–1f (ดู `git log --oneline main..step-1-api`)

---

## 1) ไฟล์ที่เปลี่ยนและหน้าที่

| ไฟล์ | หน้าที่ |
|---|---|
| `README.md` | สัญญาของระบบ: schema, API และรหัสตอบกลับ, event schema, นโยบายเมื่อส่ง Kafka ไม่สำเร็จ, config, Known limitations |
| `.env.example` | รายชื่อตัวแปรพร้อมค่าตัวอย่าง (ไม่ใช่ค่าจริง) ไฟล์นี้ commit ได้ ส่วน `.env` ห้าม commit |
| `go.mod`, `go.sum` | ชื่อ module (`order-tracker`), เวอร์ชัน Go และ dependency ที่ล็อกไว้ (`go.sum` เก็บ checksum กันไฟล์ถูกแก้) |
| `cmd/orders-api/main.go` | จุดเริ่มโปรแกรม: อ่าน config, ต่อ MongoDB, เปิด HTTP server, graceful shutdown |
| `internal/config/config.go` | อ่าน environment variable, ใส่ค่าตั้งต้น, ตรวจค่าผิด |
| `internal/order/order.go` | model `Order`/`Item`, กติกาการตรวจ input, คำนวณ `totalSatang`, ตรวจรูปแบบ id |
| `internal/httpapi/router.go` | interface `Repository`/`Pinger`, การผูก path กับ handler, `/healthz`, `/readyz` |
| `internal/httpapi/orders.go` | handler `POST /orders` และ `GET /orders/{id}`, จำกัดขนาด body, แปลง JSON ↔ model |
| `internal/httpapi/respond.go` | ฟังก์ชันส่ง JSON และรูปแบบ error กลาง |
| `internal/mongorepo/repo.go` | เก็บ/อ่าน order ใน MongoDB, ใส่ timeout ทุกการเรียก |
| `*_test.go` | เทสต์ (ดูหัวข้อ 4) |

คำว่า `internal/` ในชื่อโฟลเดอร์: Go ห้าม module อื่นนำแพ็กเกจใต้ `internal/` ไปใช้ จึงเป็นโค้ดภายในของโปรเจกต์นี้เท่านั้น

**สิ่งที่ต่างจากแผนเล็กน้อย:** handler ของ `/readyz` ทำในรอบ 1d (ทดสอบด้วยของปลอม) ส่วนการ ping MongoDB จริงทำในรอบ 1e
และ commit ของรอบ 1d (`6f59dbc`) build `cmd/orders-api` ไม่ผ่าน เพราะ `main.go` ต่อสายกับ constructor ใหม่ในรอบ 1e
แพ็กเกจใต้ `internal/` ที่ commit นั้นเทสต์ผ่านครบ

---

## 2) Flow การทำงานตามลำดับ

### ตอนเริ่มโปรแกรม (`main.go` → `run`)
1. `config.Load(os.Getenv)` อ่าน env ถ้าไม่มี `MONGO_URI` หรือ timeout ผิดรูปแบบ โปรแกรมหยุดทันทีพร้อม error
2. `signal.NotifyContext` สร้าง `ctx` ที่จะถูกยกเลิกเมื่อกด Ctrl+C หรือได้ SIGTERM
3. `mongo.Connect` สร้าง client **แต่ยังไม่ต่อจริง** โปรแกรมจึงเริ่มได้แม้ MongoDB ยังไม่ขึ้น
4. สร้าง `mongorepo.Repo` แล้วส่งให้ `httpapi.New` ในฐานะทั้ง `Repository` และ `Pinger`
5. เปิด HTTP server ใน goroutine (งานที่รันขนานกับโค้ดหลัก) แล้วรอเหตุการณ์ใดเหตุการณ์หนึ่งใน `select`

### `POST /orders`
1. ตรวจ `Content-Type` ถ้าไม่ใช่ `application/json` ตอบ 415
2. `decodeJSONBody`: ครอบ body ด้วย `MaxBytesReader` (64 KiB), ปฏิเสธ field ที่ไม่รู้จัก และปฏิเสธข้อมูลต่อท้าย
3. แปลง `itemJSON` เป็น `order.Item` แล้วเรียก `order.New` ซึ่งตรวจกติกา คำนวณยอดรวม และตั้งสถานะ `pending`
4. `repo.Create` สร้าง ObjectId ใหม่แล้ว `InsertOne` ภายใน `DB_TIMEOUT`
5. ตอบ 201 พร้อม header `Location`

### `GET /orders/{id}`
1. `r.PathValue("id")` ดึง id จาก path
2. `order.ValidID` ตรวจว่าเป็น hex 24 ตัว ถ้าไม่ใช่ตอบ 400
3. `repo.Get` ใช้ `FindOne` ถ้าไม่พบ driver คืน `mongo.ErrNoDocuments` repo แปลงเป็น `order.ErrNotFound` handler ตอบ 404
4. แปลงเป็น `orderResponse` แล้วตอบ 200

### ตอนปิดโปรแกรม (graceful shutdown)
1. ได้ Ctrl+C หรือ SIGTERM ทำให้ `ctx.Done()` ใน `select` ทำงาน
2. `server.Shutdown` หยุดรับ connection ใหม่ และรอ request ที่ค้างอยู่ให้จบ ภายใน `SHUTDOWN_TIMEOUT`
3. `client.Disconnect` ปิดการเชื่อมต่อ MongoDB **หลังสุด** เพราะ request ที่ค้างอาจยังใช้ฐานข้อมูลอยู่

---

## 3) บรรทัดสำคัญพร้อมคำอธิบาย

**`internal/order/order.go`: `ValidateItems` + `Total`**
```go
if item.Qty < 1 || item.Qty > MaxQty {
```
เพดานเหล่านี้เป็นเหตุผลเดียวที่ `Total` ปลอดภัยจากการล้นของ int64 คอมเมนต์ของ `Total` จึงบอกว่าให้เรียกกับ items ที่ตรวจแล้วเท่านั้น

**`internal/order/order.go`: `New`**
```go
created := now.UTC().Truncate(time.Millisecond)
```
MongoDB เก็บวันที่ละเอียดแค่มิลลิวินาที ถ้าไม่ตัดทิ้ง ค่าที่ได้ตอนสร้างจะละเอียดถึงนาโนวินาที แต่ค่าที่อ่านกลับจะเหลือมิลลิวินาที สองค่าจึงไม่เท่ากัน

**`internal/httpapi/router.go`: `Repository`**
```go
type Repository interface {
	Create(ctx context.Context, o order.Order) (string, error)
	Get(ctx context.Context, id string) (order.Order, error)
}
```
handler รู้จักแค่ interface นี้ ไม่รู้จัก MongoDB ในเทสต์จึงใช้ `fakeRepo` (ใน `fake_test.go`) แทนได้

**`internal/httpapi/orders.go`: `decodeJSONBody`**
```go
r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
dec.DisallowUnknownFields()
```
บรรทัดแรกจำกัดขนาด body ถ้าเกิน การอ่านจะได้ `*http.MaxBytesError` แล้วเราแปลงเป็น 413
บรรทัดที่สองทำให้ field อย่าง `totalSatang` ที่ client ส่งมาเองกลายเป็น error 400 แทนที่จะถูกเงียบทิ้ง

```go
if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
```
อ่านซ้ำอีกครั้ง ถ้าไม่ใช่ "จบไฟล์" (`io.EOF`) แปลว่ามีข้อมูลต่อท้าย object แรก

**`internal/httpapi/orders.go`: `internalError`**
log สาเหตุจริงไว้ฝั่งเซิร์ฟเวอร์ แต่ตอบ client แค่ `"internal server error"` เพื่อไม่ให้ชื่อโฮสต์หรือรายละเอียดภายในรั่ว (มีเทสต์ `TestCreateOrderDatabaseErrorReturns500WithoutDetails`)

**`internal/mongorepo/repo.go`: ทุกเมธอด**
```go
ctx, cancel := context.WithTimeout(ctx, r.timeout)
defer cancel()
```
ทุกการเรียก MongoDB มีเพดานเวลา `defer cancel()` คืนทรัพยากรของ timer เมื่อเมธอดจบ
ctx ที่รับมาคือ `r.Context()` ของ request ถ้า client ตัดการเชื่อมต่อก่อน การเรียกฐานข้อมูลก็ถูกยกเลิกด้วย

**`internal/mongorepo/repo.go`: `Ping`**
```go
return r.client.Ping(ctx, readpref.Primary())
```
`readpref.Primary()` บอกให้ ping เครื่องหลัก (primary) ซึ่งเป็นเครื่องที่รับการเขียน ตอนนี้เรามี MongoDB ตัวเดียวซึ่งเป็น primary อยู่แล้ว

**`cmd/orders-api/main.go`: `signal.NotifyContext`**
```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
```
ถ้าไม่มีบรรทัดนี้ Ctrl+C หรือ SIGTERM จะฆ่า process ทันที request ที่กำลังทำงานจะถูกตัดกลางทาง

**ที่มาของเวอร์ชันและพฤติกรรมที่ใช้**
- Go 1.27.4: `go version` บนเครื่อง และตรงกับรุ่น stable ล่าสุดใน https://go.dev/dl/?mode=json
- `go.mongodb.org/mongo-driver/v2` v2.10.1: https://proxy.golang.org/go.mongodb.org/mongo-driver/v2/@latest (เผยแพร่ 2026-11-19)
- `mongo.Connect(options.Client().ApplyURI(uri))` ไม่รับ context และ `FindOne` คืน `ErrNoDocuments` เมื่อไม่พบ: https://pkg.go.dev/go.mongodb.org/mongo-driver/v2/mongo
- pattern แบบ `"GET /orders/{id}"` และ GET ครอบคลุม HEAD ด้วย: https://pkg.go.dev/net/http (หัวข้อ Patterns)
- การตอบ 405 พร้อม header `Allow` เมื่อ path ตรงแต่ method ไม่ตรง: ยืนยันจากเทสต์ `TestWrongMethodReturns405` ที่รันจริง ผมยังไม่เจอประโยคนี้ในหน้าเอกสาร

---

## 4) คำสั่งที่เจ้าของต้องรันเอง และผลที่ควรเห็น

ทุกคำสั่งด้านล่างรันใน **PowerShell** ที่โฟลเดอร์ `D:\order-tracker` บน branch `step-1-api`

**ผลที่ควรเห็น** ของแต่ละข้อแยกไว้ที่ `docs/answers/step-1.md` หัวข้อ "ผลที่ควรเห็น" เปิดหลังเขียนคำทำนายและรันเสร็จแล้ว

### 4.1 เทสต์ที่ไม่ต้องใช้ฐานข้อมูล

```powershell
go test ./...
go test -v ./internal/mongorepo/
```

**ทำนายก่อนรัน** (เขียนคำทำนายของคุณก่อนรัน: แต่ละแพ็กเกจจะผ่าน ไม่ผ่าน หรือข้าม? เทสต์ใดใน mongorepo จะ SKIP และเทสต์ใดจะ PASS?):

> _(เจ้าของเขียน)_

### 4.2 เตรียม `.env` (ทำเองทั้งหมด ผมไม่อ่านไฟล์นี้)

```powershell
Copy-Item .env.example .env
code .env    # หรือเปิดด้วย editor อื่น
```

แก้ค่า `change-me-user` และ `change-me-password` ทั้ง 3 บรรทัดให้ตรงกัน (`MONGO_INITDB_ROOT_*`, `MONGO_URI`, `MONGO_TEST_URI`)

ข้อควรรู้ (พร้อมที่มา):
- **อย่าใส่เครื่องหมายคำพูดครอบค่า** เอกสาร `docker run --env-file` บอกรูปแบบไว้แค่ `<variable>=value` และไม่ได้บอกว่าตัด quote ออกให้
  ที่มา: https://docs.docker.com/reference/cli/docker/container/run/ (หัวข้อ Set environment variables)
- `#` ที่ไม่ได้อยู่ต้นบรรทัดจะกลายเป็นส่วนหนึ่งของค่า (เอกสารหน้าเดียวกัน)
- ถ้ารหัสผ่านมีอักขระ `$ : / ? # [ ] @` ต้องแปลงเป็น percent encoding **เฉพาะในบรรทัด URI** (เช่น `@` เป็น `%40`)
  แต่ใน `MONGO_INITDB_ROOT_PASSWORD` ให้ใส่ตามจริง
  ที่มา: https://www.mongodb.com/docs/manual/reference/connection-string-formats/ (ตาราง Connection String Components)
  วิธีง่ายสุด: ใช้รหัสผ่านที่มีแค่ตัวอักษรกับตัวเลขแต่ยาว
- `authSource=admin` ใน URI: ผู้ใช้ที่ image สร้างจะอยู่ในฐาน `admin`
  ที่มา: https://hub.docker.com/_/mongo (หัวข้อ `MONGO_INITDB_ROOT_USERNAME`, `MONGO_INITDB_ROOT_PASSWORD`)
- **เรื่องที่เอกสารไม่ยืนยัน: line ending ของ `.env`** บน Windows ไฟล์ที่ copy มาจะเป็น CRLF (git ของเครื่องนี้แปลง LF เป็น CRLF ตอน checkout)
  เอกสาร Docker ไม่ได้บอกว่าตัด `\r` ท้ายบรรทัดหรือไม่ ถ้าไม่ตัด รหัสผ่านใน container จะมี `\r` ติดท้าย
  ผมไม่เดาคำตอบ วิธีที่ปลอดภัยคือบันทึก `.env` เป็น LF (VS Code: คลิก `CRLF` ที่แถบล่างขวา เลือก `LF` แล้ว save)

### 4.3 เปิด MongoDB ชั่วคราว (คำสั่งนี้ใช้รหัสผ่านจาก `.env`)

```powershell
docker run -d --rm --name orders-mongo-test `
  --env-file .env `
  -p 127.0.0.1:27017:27017 `
  mongo:9.0.8-resolute `
  --wiredTigerCacheSizeGB 0.5
```

| ส่วนของคำสั่ง | ทำอะไร | ที่มา |
|---|---|---|
| `-d` | รันเบื้องหลัง | docs.docker.com …/container/run/ (Detached mode) |
| `--rm` | หยุดแล้วลบ container และ anonymous volume ให้ **ข้อมูลหายหมด** ซึ่งตั้งใจไว้สำหรับเทสต์ | หน้าเดียวกัน (Clean up `--rm`) |
| `--env-file .env` | ส่งตัวแปรจากไฟล์ รหัสผ่านจึงไม่ปรากฏในคำสั่งและใน history ของ PowerShell | หน้าเดียวกัน (Set environment variables) |
| `-p 127.0.0.1:27017:27017` | เปิดพอร์ตเฉพาะเครื่องตัวเอง ถ้าไม่ใส่ IP Docker จะเปิดทุก interface (`0.0.0.0`) | หน้าเดียวกัน (Publish or expose port) |
| `mongo:9.0.8-resolute` | แท็กที่มีเวอร์ชันเต็ม (ไม่ใช้ `latest`) เป็นรุ่นล่าสุดของ image ทางการ | https://github.com/docker-library/official-images/blob/master/library/mongo |
| `MONGO_INITDB_ROOT_USERNAME` / `_PASSWORD` | image สร้างผู้ใช้ root ใน `admin` **เฉพาะตอน data directory ว่าง** | https://hub.docker.com/_/mongo (Environment Variables) |
| `--wiredTigerCacheSizeGB 0.5` | อาร์กิวเมนต์หลังชื่อ image ส่งต่อให้ `mongod` ค่าเป็น float จำกัดแคชภายในของ WiredTiger ค่า 0.5 มาจาก CLAUDE.md | https://hub.docker.com/_/mongo (Customize configuration without configuration file) และ https://www.mongodb.com/docs/manual/reference/program/mongod/ (WiredTiger Options) |

**ข้อแลกเปลี่ยนของ `--env-file`:** ค่าใน `.env` ทุกตัว (รวม `MONGO_URI`) เข้าไปเป็น env ของ container
และคนที่สั่ง `docker inspect orders-mongo-test` ได้จะเห็นรหัสผ่าน ทางที่ปลอดภัยกว่าคือ `MONGO_INITDB_ROOT_PASSWORD_FILE`
(image รองรับ `_FILE` ตาม https://hub.docker.com/_/mongo หัวข้อ Docker Secrets) แต่ต้องมีไฟล์รหัสผ่านแยก ซึ่งขัดกับกติกา "เก็บใน `.env` เท่านั้น"
ถ้าจะใช้ทางนี้ ต้องตัดสินใจเปลี่ยนกติกาก่อน

**เรื่อง memory limit ของ container:** ขั้นนี้ยังไม่ใส่ `--memory` เพราะผมไม่มีตัวเลขที่วัดได้จริง
ให้วัดด้วย `docker stats --no-stream orders-mongo-test` แล้วจดไว้ใช้ตั้ง limit ใน compose ขั้น 2

ตรวจว่าขึ้นแล้ว:
```powershell
docker ps --filter name=orders-mongo-test
docker stats --no-stream orders-mongo-test
```

### 4.4 โหลด `.env` เข้า PowerShell session นี้ (ไม่แสดงค่าบนจอ)

```powershell
Get-Content .env | Where-Object { $_ -match '^[A-Za-z_][A-Za-z0-9_]*=' } | ForEach-Object {
  $name, $value = $_ -split '=', 2
  Set-Item -Path "Env:$name" -Value $value
}
```
ค่าจะอยู่เฉพาะหน้าต่าง PowerShell นี้ ปิดหน้าต่างแล้วหายไป

### 4.5 integration test กับ MongoDB จริง

```powershell
go test -v ./internal/mongorepo/
```

**ทำนายก่อนรัน** (ครั้งนี้มี `MONGO_TEST_URI` แล้ว ผลจะต่างจาก 4.1 อย่างไร? database ที่เทสต์สร้างจะยังอยู่หลังเทสต์จบไหม?):

> _(เจ้าของเขียน)_

### 4.6 รัน API แล้วยิง request

หน้าต่างที่ 1 (ทำ 4.4 ในหน้าต่างนี้ก่อน):
```powershell
go run ./cmd/orders-api
```

หน้าต่างที่ 2 (ใช้ `curl.exe` ที่มากับ Windows 11 ต้องพิมพ์ `.exe` เพราะใน Windows PowerShell 5.1 คำว่า `curl` เฉยๆ เป็น alias ของ `Invoke-WebRequest`):
```powershell
curl.exe -i http://127.0.0.1:8080/healthz
curl.exe -i http://127.0.0.1:8080/readyz
curl.exe -i -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":2,\"unitPriceSatang\":35000}]}'
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้จากบรรทัดก่อน>
curl.exe -i http://127.0.0.1:8080/orders/not-an-id
curl.exe -i -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw '{\"items\":[{\"sku\":\"A\",\"qty\":1,\"unitPriceSatang\":1}],\"totalSatang\":1}'
```
(ใน Windows PowerShell 5.1 ต้องใส่ `\"` ใน JSON เพราะ PowerShell ตัด `"` ออกตอนส่งให้โปรแกรมภายนอก)

**ทำนายก่อนรัน** (แต่ละบรรทัดได้รหัสอะไร? บรรทัดสุดท้ายได้ `code` อะไร?):

> _(เจ้าของเขียน)_

### 4.7 ทดสอบ graceful shutdown

กด **Ctrl+C** ในหน้าต่างที่ 1

**ทำนายก่อนรัน** (log บรรทัดไหนจะออกมา และเรียงลำดับอย่างไร?):

> _(เจ้าของเขียน)_

แล้วลองอีกแบบ: หยุด MongoDB ก่อน (`docker stop orders-mongo-test`) ขณะที่ API ยังรันอยู่ แล้วยิง `/healthz` กับ `/readyz`

**ทำนายก่อนรัน**:

> _(เจ้าของเขียน)_

### 4.8 เก็บกวาด (ปล่อย RAM คืน)

```powershell
docker stop orders-mongo-test          # --rm จะลบ container และข้อมูลให้
Remove-Item Env:MONGO_*                # ลบตัวแปรที่โหลดไว้ใน session นี้
```

---

## 5) อ่านโค้ดแล้วตอบ

ตอบจากโค้ดใน branch นี้ เฉลยอยู่ที่ `docs/answers/step-1.md` (ลองตอบเองก่อนเปิด)

1. **int64 ล้น:** ถ้าลบเงื่อนไขของ `unitPriceSatang` ใน `ValidateItems` ทิ้ง แล้ว client ส่ง 1 รายการคือ `qty = 2`, `unitPriceSatang = 9223372036854775807`
   `Total` จะคืนค่าอะไร Go จะ error หรือ panic ไหม และทำไมเรื่องนี้อันตรายกับระบบเงิน?
   แล้วกับโค้ดปัจจุบัน (ยังมีเงื่อนไขครบ) request เดียวกันได้รหัสตอบกลับและ `code` อะไร?
   ถ้าเปลี่ยนราคาเป็น `9223372036854775808` (มากกว่า int64 อีก 1) จะได้ `code` อะไร และเกิดที่ฟังก์ชันไหน?
2. ใน `getOrder` (`internal/httpapi/orders.go`) ถ้าลบการเรียก `order.ValidID(id)` ทิ้ง แล้วเรียก `GET /orders/xyz` กับ MongoDB repo จริง จะได้รหัสอะไร?
   ไล่ตามโค้ดว่า error ตัวไหนเดินทางจาก `mongorepo.Get` มาถึง handler และ handler จัดการมันอย่างไร
3. ถ้าลบ `.Truncate(time.Millisecond)` ใน `order.New` เทสต์ใดจะล้มบ้าง? เทสต์ไหนล้มเสมอ และเทสต์ไหนล้มเฉพาะตอนมี `MONGO_TEST_URI`?
4. ใน `TestHealthzReturnsOKEvenWhenDatabaseIsDown` และ `TestReadyz` ค่า `repo.err` ทำให้ `/healthz` กับ `/readyz` ต่างกันอย่างไร?
   ชี้บรรทัดใน `router.go` ที่ทำให้ต่างกัน และอธิบายว่าทำไมสัญญาจึงต้องการให้ต่างกัน
5. ใน `run` (`cmd/orders-api/main.go`) ถ้าย้าย `client.Disconnect(...)` ไปไว้**ก่อน** `server.Shutdown(...)` request ที่กำลังบันทึก order อยู่ตอนกด Ctrl+C จะได้ผลอย่างไร?
</content>
