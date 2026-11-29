# เฉลยขั้นที่ 1

> เปิดไฟล์นี้หลังจากตอบคำถามและเขียนคำทำนายใน `docs/walkthrough-1.md` แล้ว

---

## ผลที่ควรเห็น (หัวข้อ 4 ของ walkthrough)

### 4.1 `go test ./...`
- `internal/config`, `internal/httpapi`, `internal/order` ได้ `ok`
- `cmd/orders-api` ได้ `[no test files]`
- `internal/mongorepo` ได้ `ok` เหมือนกัน แต่ใน `-v` จะเห็นเทสต์ 3 ตัวที่ต้องใช้ฐานข้อมูลเป็น `--- SKIP` พร้อมข้อความ
  `MONGO_TEST_URI is not set; skipping MongoDB integration test`
  และ `TestPingStopsAtRepoTimeout` เป็น `--- PASS` ใช้เวลาประมาณ 0.3 วินาที (เท่ากับ timeout ที่ตั้งในเทสต์)
- ข้อสังเกต: `go test` รายงาน `ok` แม้มีเทสต์ถูก skip ดังนั้น "ok" ไม่ได้แปลว่าเทสต์ฐานข้อมูลได้รันแล้ว ต้องดูด้วย `-v`

### 4.3 `docker run`
- ได้ container id ยาว 64 ตัวอักษร 1 บรรทัด
- `docker ps` เห็น `orders-mongo-test` และคอลัมน์ PORTS เป็น `127.0.0.1:27017->27017/tcp`
- `docker stats` แสดง MEM USAGE (จดตัวเลขไว้ใช้ในขั้น 2)

### 4.5 integration test
- เทสต์ทั้ง 4 ตัวเป็น `--- PASS` ไม่มี SKIP
- database `it_orders_<สุ่ม>` ถูกลบใน `t.Cleanup` หลังแต่ละเทสต์ จึงไม่เหลือค้าง

### 4.6 request
| คำสั่ง | ผล |
|---|---|
| `/healthz` | `200` `{"status":"ok"}` |
| `/readyz` | `200` `{"status":"ready"}` |
| `POST /orders` (ถูกต้อง) | `201` มี header `Location: /orders/<id>` และ body `{"id":"<id>","status":"pending"}` |
| `GET /orders/<id>` | `200` เอกสารเต็ม `totalSatang` = 70000 |
| `GET /orders/not-an-id` | `400` `code` = `invalid_id` |
| `POST` ที่มี `totalSatang` | `400` `code` = `invalid_body` ข้อความมี `unknown field "totalSatang"` |

### 4.7 graceful shutdown
- กด Ctrl+C: log `shutdown signal received` ตามด้วย `orders-api stopped cleanly`
- หยุด MongoDB แล้วยิง: `/healthz` ยังได้ `200` ส่วน `/readyz` ได้ `503` `not_ready` (รอได้นานสุดเท่า `DB_TIMEOUT` คือ 3 วินาที)
  ในหน้าต่างที่ 1 จะเห็น log ระดับ `WARN` ข้อความ `readiness check failed`

ถ้าผลจริงต่างจากนี้ จดสิ่งที่เห็นไว้ แล้วนำมาคุยกัน ผลที่ต่างคือสิ่งที่ควรเรียนรู้ ไม่ใช่สิ่งที่ต้องซ่อน

---

## อ่านโค้ดแล้วตอบ

### ข้อ 1: int64 ล้น
- ถ้าไม่มีเพดาน: `2 × 9223372036854775807` ล้น int64 ผลจริงคือ 2^64 − 2 ซึ่งพอวนรอบ (wrap around) แล้วได้ **`-2`**
  Go **ไม่ error และไม่ panic** การคูณจำนวนเต็มที่ล้นใน Go จะวนรอบเงียบๆ ตามสเปกของภาษา
- ทำไมอันตราย: ยอดรวมกลายเป็นติดลบหรือเป็นตัวเลขที่ดูปกติแต่ผิด ระบบอาจ "คืนเงิน" หรือคิดเงินผิดโดยไม่มี error ให้เห็นใน log
- โค้ดปัจจุบัน: `ValidateItems` เจอ `unitPriceSatang > MaxUnitPriceSatang` ก่อนถึง `Total` จึงตอบ **400** `code` = **`validation_failed`**
  ข้อความคือ `items[0].unitPriceSatang: must be between 0 and 100000000`
- ราคา `9223372036854775808`: ค่านี้ใส่ใน `int64` ไม่ได้ `dec.Decode` ใน `decodeJSONBody` จึงคืน error ตั้งแต่ตอนแปลง JSON
  ได้ **400** `code` = **`invalid_body`** (เทสต์ `price bigger than int64` ใน `orders_test.go` ยืนยันข้อนี้)

### ข้อ 2: ลบ `order.ValidID` ออกจาก `getOrder`
- `mongorepo.Get` เรียก `bson.ObjectIDFromHex("xyz")` ซึ่งล้มเหลว เมธอดจึงคืน `order.ErrInvalidID`
- ใน `getOrder` มีแค่ `errors.Is(err, order.ErrNotFound)` ที่แปลงเป็น 404 error อื่นทั้งหมดไปที่ `internalError`
- ผลคือ **500** `code` = `internal` ซึ่งผิดสัญญา (สัญญาบอกว่า id ผิดรูปแบบต้องได้ 400)
- บทเรียน: การตรวจใน handler คือสิ่งที่ทำให้สัญญาเป็นจริง ส่วน `ErrInvalidID` ใน repo เป็นด่านสำรอง

### ข้อ 3: ลบ `.Truncate(time.Millisecond)`
- **ล้มเสมอ:** `TestNewBuildsPendingOrder` เพราะเวลาที่ใส่มีนาโนวินาที `123_456_789` แต่เทสต์คาดว่าเหลือ `123_000_000`
- **ล้มเฉพาะตอนมี `MONGO_TEST_URI`:** `TestRepoCreateThenGetReturnsSameOrder` ใช้ `time.Now()` ซึ่งละเอียดกว่ามิลลิวินาที
  ค่าที่อ่านกลับจาก MongoDB เหลือมิลลิวินาที `Equal` จึงได้ false
- **ไม่ล้ม:** `TestGetOrder` ใน httpapi เพราะ `fixedNow` ละเอียดแค่มิลลิวินาทีอยู่แล้ว และ fake repo เก็บค่าในหน่วยความจำโดยไม่ตัดทิ้ง

### ข้อ 4: `/healthz` กับ `/readyz`
- `repo.err` ไม่มีผลกับ `/healthz` เพราะ `healthz` ใน `router.go` ไม่เรียกอะไรเลย มันแค่ `writeJSON(w, http.StatusOK, ...)`
- `readyz` เรียก `a.pinger.Ping(r.Context())` ถ้าได้ error จะตอบ 503
- เหตุผลตามสัญญา: liveness ("ยังทำงานอยู่ไหม") กับ readiness ("พร้อมรับงานไหม") ใช้ตัดสินใจคนละเรื่อง
  liveness ล้มแปลว่า "restart เลย" readiness ล้มแปลว่า "อย่าเพิ่งส่ง traffic มา"
  ถ้าฐานข้อมูลล่มแล้ว liveness ล้มตาม การ restart แอปไม่ได้ช่วยอะไรเลย

### ข้อ 5: ปิด MongoDB ก่อนปิด HTTP server
- request ที่กำลังทำงานอยู่จะเรียก `InsertOne` บน client ที่ disconnect แล้ว driver จะคืน error
  handler จึงตอบ **500** และ order นั้นอาจไม่ถูกบันทึก
- ลำดับที่ถูกคือ หยุดรับงานใหม่และรองานเก่าให้จบ (`server.Shutdown`) แล้วค่อยปิดทรัพยากรที่งานเก่าใช้ (`client.Disconnect`)
</content>
