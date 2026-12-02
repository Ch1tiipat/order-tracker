# เฉลยขั้นที่ 3

> เปิดไฟล์นี้หลังจากตอบคำถามและเขียนคำทำนายใน `docs/walkthrough-3.md` แล้ว

---

## ผลที่ควรเห็น (หัวข้อ 4 ของ walkthrough)

ผลด้านล่างมาจากการรันจริงของผมเมื่อ 2026-12-02 ตัวเลขเวลาและ id ของคุณจะต่างกัน
ผมไม่ได้รันคำสั่ง PowerShell ทีละบรรทัดตาม walkthrough แต่รันขั้นตอนเดียวกันจาก Git Bash/Python
ข้อที่เขียนว่า **ยังไม่ได้รัน** คือส่วนที่ผมไม่ได้ทดสอบเลย

### 4.1 config และ build
- ถ้า `.env` ครบ `docker compose config --quiet` ไม่แสดงอะไร
- ถ้าไม่มี `REDIS_PASSWORD` จะเห็น `required variable REDIS_PASSWORD is missing a value: set REDIS_PASSWORD in .env`
  ข้อความนี้ขึ้นกับ `exec`, `logs`, `ps` ด้วย ไม่ใช่แค่ `up`

### 4.2 up
- `--wait` แสดง `Healthy` ทั้ง 3 container
- `docker compose ps`: `mongo` และ `redis` เป็น `(healthy)` ส่วน `orders-api` ไม่มี `(healthy)` เพราะไม่มี healthcheck (จากขั้น 2)
- log ของ api: `order cache enabled` แล้ว `orders-api listening`
- `maxmemory` = `67108864` (64 × 1024 × 1024), `maxmemory-policy` = `allkeys-lru`, `save` = ค่าว่าง
- `redis-cli` ไม่ถามรหัส เพราะ container มี env `REDISCLI_AUTH` อยู่แล้ว

### 4.3 HIT / MISS
| คำสั่ง | ผล |
|---|---|
| GET ครั้งแรก | `200` `X-Cache: MISS` |
| GET ครั้งที่สอง | `200` `X-Cache: HIT` |
| หลังรอ 40 วินาที | `200` `X-Cache: MISS` (key หมดอายุแล้ว TTL ตอนนั้นเป็น `-2`) |
| `ffff…ffff` | `404` `X-Cache: MISS` |
| `not-an-id` | `400` ไม่มี `X-Cache` |

### 4.4 key และ TTL
- `--scan` แสดง `order:v1:<id>`
- `GET` ได้ JSON เช่น `{"id":"…","items":[{"sku":"BOOK-001","qty":2,"unitPriceSatang":35000}],"totalSatang":70000,"status":"pending",…}`
- `TTL` ลดลงจาก `30` ไปเรื่อยๆ (ประมาณ 30 → 20 → ต่ำกว่า 0) ค่าสุดท้ายเป็น `-2` แปลว่าไม่มี key นี้แล้ว (`-1` แปลว่ามี key แต่ไม่มีวันหมดอายุ)

### 4.5 stale cache
ผลที่ผมรัน:
```
1: pending  X-Cache: MISS
2: pending  X-Cache: HIT
updateOne → modifiedCount 1
3: pending  X-Cache: HIT    TTL=28   ← ค่าเก่า: MongoDB เป็น processed แล้ว
DEL → 1
4: processed X-Cache: MISS
5: processed X-Cache: HIT
```
ถ้าไม่ `DEL` ค่าเก่าค้างได้นานสูงสุดเท่า TTL ที่เหลือ (ไม่เกิน 30 วินาที) แล้ว GET ถัดไปจะเป็น `MISS` และ `processed`
ส่วนรอบ "ไม่ DEL รอ TTL หมด" กับ stale **ยังไม่ได้รัน** แต่การหมดอายุแบบเดียวกันรันแล้วใน 4.3

### 4.6 Redis ล่ม
- GET: `200` `X-Cache: BYPASS` ใช้เวลาประมาณ `0.21s` (วัดได้ 0.2096s และ 0.2102s ใกล้กับ `REDIS_TIMEOUT` 200ms)
- `/readyz`: `200` (เช็กแค่ MongoDB)
- log: `"msg":"cache get failed, reading database",…,"error":"redis get order:v1:<id>: context deadline exceeded"`
- หลัง `start redis`: `MISS` แล้ว `HIT` (ใช้เวลาประมาณ 0.006s)

### 4.7 ค่าเสียรูป
- GET แรก: `200` `X-Cache: MISS` และ log `malformed cache value, treating as miss`
- GET ถัดไป: `200` `X-Cache: HIT` เพราะ `Set` เขียน JSON ที่ถูกต้องทับไปแล้ว

### 4.8 หน่วยความจำ
ตัวเลขอยู่ในตารางของ walkthrough-3 ข้อ 4.8 คำสั่ง PowerShell 200 ครั้งในหัวข้อนั้น **ยังไม่ได้รัน** ผมวัดด้วยโหลด 1,000 order แทน

### 4.9 เทสต์
- `go vet ./...` ไม่มี output
- `go test ./...` ได้ `ok` ทุกแพ็กเกจ (ไม่มี Redis ก็ผ่าน เพราะ integration test จะ skip ทั้ง 4 ตัว)
- integration test กับ Redis ใน compose: PASS ทั้ง 5 เทสต์ของแพ็กเกจ และ `--scan --pattern "test:*"` ไม่เหลือ key

### 4.10 API เริ่มตอน Redis ปิด
- log: `order cache enabled` แล้ว `orders-api listening` (ไม่มี error ตอนเริ่ม เพราะ go-redis ยังไม่ต่อจนกว่าจะมีคำสั่งแรก)
- `/healthz` 200, `/readyz` 200, GET ได้ `200` `X-Cache: BYPASS`

---

## เฉลย "อ่านโค้ดแล้วตอบ"

1. ยังได้ `200` และ `X-Cache: BYPASS` เพราะ `cacheStatus` ยังเป็น `cacheBypass` (Get error จึงไม่เข้า `default`)
   แต่ handler จะเรียก `Set` ด้วย ซึ่งรอจน timeout อีกครั้ง เวลาตอบจึงเพิ่มจากประมาณ 0.2s เป็นประมาณ 0.4s
   ค่าคือ `REDIS_TIMEOUT` ตั้งต้น `200*time.Millisecond` ใน `config.go` ซึ่ง `cache.go` ใช้ใน `context.WithTimeout` ทั้งใน `Get` และ `Set`

2. ได้ panic ภายใน handler (`net/http` จับ panic แล้วปิด connection client จึงไม่ได้ response ปกติ)
   เพราะ `New` รับพารามิเตอร์เป็น interface `OrderCache` เมื่อส่ง `*rediscache.Cache` ที่เป็น `nil` เข้าไป
   interface จะเก็บชนิด `*rediscache.Cache` ไว้พร้อมค่า nil จึง**ไม่เท่ากับ** `nil` (เป็น typed nil)
   `a.cache != nil` จึงเป็นจริง แล้ว `c.Get` อ่าน `c.timeout` จาก pointer ที่เป็น nil จึง panic
   โค้ดจริงประกาศ `var cache httpapi.OrderCache` ค่าจึงเป็น interface ที่ nil จริงๆ

3. `redis` ยัง `(healthy)` เพราะ healthcheck ใช้ `REDISCLI_AUTH` ของบริการ redis เอง ซึ่งมาจากตัวแปรเดียวกับ `--requirepass`
   `/readyz` ได้ `200` เพราะ `readyz` เรียกแค่ `pinger.Ping` (MongoDB)
   GET ทุกครั้งได้ `200` `X-Cache: BYPASS`: `c.client.Get` คืน error `WRONGPASS` ซึ่งไม่ใช่ `redis.Nil`
   `cache.Get` จึงคืน `fmt.Errorf("redis get …")` แล้ว `getOrder` เข้า `case err != nil:`
   (ผมไม่ได้รันกรณีนี้ใน compose แต่รันส่วน `WRONGPASS` กับ redis-cli ใน A3 แล้ว)

4. ได้ `200` พร้อม `X-Cache: MISS` และข้อมูลของ **order A** จาก MongoDB
   เพราะ `json.Unmarshal` ผ่าน แต่ `e.ID != id` (id ของ B ไม่เท่ากับ id ของ A ที่ขอ) จึงถูกนับเป็นค่าเสียรูป
   จากนั้น handler `Set` order A ทับ key นี้ ค่าใน key จึงกลายเป็น JSON ของ order A
   ถ้าไม่มีเงื่อนไข `e.ID != id` ผู้ใช้จะได้ข้อมูลของ order B ด้วย `HIT`

5. มาจากค่าตั้งต้นใน `config.go`: `parsePositiveDuration("CACHE_TTL", getenv("CACHE_TTL"), 30*time.Second)` (env ว่างจึงใช้ 30s)
   ถ้าตั้ง `0s` `parsePositiveDuration` จะคืน error `CACHE_TTL: must be greater than zero, got 0s`
   `run` คืน error, `main` log `orders-api stopped with error` แล้ว `os.Exit(1)` container จึงหยุดทันทีหลังเริ่ม
   (compose นี้ไม่มี `restart:` จึงไม่เริ่มใหม่เอง)
