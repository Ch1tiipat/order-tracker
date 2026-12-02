# Walkthrough ขั้นที่ 3: Redis cache

branch: `step-3-redis` (แตกจาก `main` ที่ `594cbb6`) · ดู commit ด้วย `git log --oneline main..step-3-redis`

**สิ่งที่ต่างจากแผน:**
- healthcheck ของ redis เป็น `redis-cli -e ping` (มี `-e`) ไม่ใช่ `redis-cli ping` เฉยๆ
  เพราะทดสอบแล้วว่า `redis-cli ping` คืน exit code `0` แม้รหัสผิด (`WRONGPASS`) หรือไม่ส่งรหัส (`NOAUTH`) ส่วน `-e` ทำให้คืน `1`
- เมื่อ Redis `Get` error (`BYPASS`) handler **ไม่เรียก** `Set` ต่อ เพื่อไม่ให้ request รอ timeout ซ้ำเป็นรอบที่สอง
- `go get` ยกรุ่น `golang.org/x/sys` (dependency ทางอ้อม) จาก v0.47.0 เป็น v0.50.0 ตามที่ go-redis v9.24.1 ต้องการ

---

## 1) ไฟล์ที่เปลี่ยนและหน้าที่

| ไฟล์ | หน้าที่ |
|---|---|
| `internal/config/config.go` (+ test) | อ่าน `REDIS_ADDR`, `REDIS_PASSWORD`, `REDIS_TIMEOUT` (ค่าตั้งต้น 200ms), `CACHE_TTL` (ค่าตั้งต้น 30s) |
| `internal/rediscache/cache.go` | สร้าง client ของ go-redis และ `Cache` ที่มี `Get`/`Set` เก็บ order เป็น JSON ที่ key `order:v1:<id>` |
| `internal/rediscache/cache_timeout_test.go` | เทสต์ที่ไม่ต้องมี Redis: ชี้ไปพอร์ตที่ไม่มีใครฟัง แล้วดูว่า `Get` ยอมแพ้ตาม timeout |
| `internal/rediscache/cache_integration_test.go` | เทสต์กับ Redis จริง (ต้องตั้ง `REDIS_TEST_ADDR` ไม่ตั้งจะ skip) ใช้ prefix สุ่มต่อเทสต์และลบ key ตอนจบ |
| `internal/httpapi/router.go` | interface `OrderCache` และพารามิเตอร์ `cache` ใน `New` (`nil` = ปิด cache) |
| `internal/httpapi/orders.go` | `getOrder` แบบ cache-aside และ header `X-Cache` |
| `internal/httpapi/fake_test.go`, `orders_test.go`, `health_test.go` | `fakeCache`, ตัวนับ `getCalls` ใน `fakeRepo` และเทสต์ HIT/MISS/BYPASS/404/400/500 |
| `cmd/orders-api/main.go` | สร้าง cache เมื่อมี `REDIS_ADDR` และปิด Redis ตอน shutdown |
| `compose.yaml` | บริการ `redis` และ env ใหม่ของ `orders-api` ใช้แท็ก `step3` |
| `.env.example` | `REDIS_PASSWORD`, `REDIS_ADDR`, `REDIS_TEST_ADDR`, `REDIS_TEST_PASSWORD` (ค่าตัวอย่างเท่านั้น) |
| `go.mod`, `go.sum` | `github.com/redis/go-redis/v9 v9.24.1` |
| `README.md` | สัญญา `X-Cache`, config, หัวข้อ cache และ stale cache, Known limitations |
| `docs/answers/step-3.md` | ผลที่ควรเห็น และเฉลย |

---

## 2) Flow การทำงานตามลำดับ

### ตอนเริ่มโปรแกรม (`main.go`)
1. `config.Load` อ่าน env ถ้า `REDIS_ADDR` ว่าง ตัวแปร `cache` จะเป็น `nil` แล้ว log `REDIS_ADDR is empty, order cache disabled`
2. ถ้ามี `REDIS_ADDR` จะเรียก `rediscache.NewClient` ซึ่ง**ยังไม่ต่อ Redis** (go-redis ต่อเมื่อส่งคำสั่งแรก)
   ทดสอบแล้ว: ปิด redis แล้วเริ่ม orders-api ใหม่ API ยังเริ่มได้ `/readyz` ได้ 200 และ GET ได้ `BYPASS`
3. log `order cache enabled` แล้วจึง `orders-api listening`

### `GET /orders/{id}` (`orders.go`)
1. id ผิดรูปแบบ → 400 (ไม่มี `X-Cache`)
2. ถ้า cache ปิด → ข้ามไปข้อ 4 ด้วยสถานะ `BYPASS`
3. `cache.Get` (จำกัดเวลาที่ `REDIS_TIMEOUT`)
   - error (Redis ล่ม/timeout/รหัสผิด) → log warn แล้วใช้สถานะ `BYPASS`
   - เจอ → ตอบ 200 พร้อม `X-Cache: HIT` **จบ ไม่แตะ MongoDB**
   - ไม่เจอ หรือค่าเสียรูป → สถานะ `MISS`
4. `repo.Get` จาก MongoDB
   - ไม่พบ → 404 พร้อม `X-Cache` ตามสถานะ (ไม่เขียน cache)
   - error → 500 (ไม่มี `X-Cache`)
5. ถ้าสถานะเป็น `MISS` → `cache.Set` (TTL = `CACHE_TTL`) ถ้า Set ล้มเหลวแค่ log warn
6. ตอบ 200 พร้อม `X-Cache` ตามสถานะ

### `docker compose up -d --wait`
1. compose แทน `${REDIS_PASSWORD:?…}` จาก `.env` ถ้าไม่มี จะหยุดทุกคำสั่ง (รวม `ps`, `logs`, `exec`)
2. เริ่ม `mongo` และ `redis` พร้อมกัน
3. `orders-api` เริ่มเมื่อ `mongo` เป็น healthy **และ** `redis` เริ่มแล้ว (`service_started` ไม่รอ healthy)
4. healthcheck ของ redis: `redis-cli -e ping` อ่านรหัสจาก env `REDISCLI_AUTH`

---

## 3) บรรทัดสำคัญพร้อมคำอธิบาย

**`internal/rediscache/cache.go`**
```go
ContextTimeoutEnabled: true,
```
ทำให้ go-redis เคารพ deadline ของ `ctx` ที่เราส่งให้ ถ้าลบบรรทัดนี้ `context.WithTimeout(ctx, c.timeout)` จะไม่มีผลกับ socket
เวลา Redis ล่ม request จะรอตาม `ReadTimeout`/`DialTimeout` ของ client แทน

```go
if err := json.Unmarshal(raw, &e); err != nil || e.ID != id {
    c.logger.Warn("malformed cache value, treating as miss", ...)
    return order.Order{}, false, nil
}
```
ค่าที่อ่านไม่ได้ถูกรายงานว่า "ไม่เจอ" ไม่ใช่ error handler จึงไปอ่าน MongoDB แล้ว `Set` ทับค่าที่เสีย
ถ้าคืน `err` แทน จะได้ `BYPASS` ทุกครั้งและค่าที่เสียจะค้างอยู่จนหมด TTL เพราะ handler ไม่ `Set` ตอน `BYPASS`

**`internal/httpapi/orders.go`**
```go
case err != nil:
    a.logger.Warn("cache get failed, reading database", ...)
```
ไม่ `return` แต่ไปอ่าน MongoDB ต่อ ถ้าลบ case นี้แล้วให้ error ไปเข้า `default` สถานะจะเป็น `MISS` และ handler จะ `Set` ซึ่งรอ timeout ซ้ำอีกรอบ

```go
if cacheStatus == cacheMiss {
    if err := a.cache.Set(r.Context(), loaded); err != nil {
```
เขียน cache เฉพาะตอน `MISS` ถ้าเปลี่ยนเป็น `a.cache != nil` ตอน Redis ล่ม request จะรอ 2 เท่าของ `REDIS_TIMEOUT`

**`cmd/orders-api/main.go`**
```go
var cache httpapi.OrderCache
```
ประกาศเป็นชนิด interface ถ้า `REDIS_ADDR` ว่างค่าจะเป็น `nil` จริง และ `a.cache != nil` ใน handler จะเป็น false

**`compose.yaml`**
```yaml
- --save
- ""
```
ส่ง string ว่างเป็นอาร์กิวเมนต์ ทำให้ปิด RDB snapshot ตรวจแล้วด้วย `CONFIG GET save` ได้ค่าว่าง

```yaml
test: ["CMD", "redis-cli", "-e", "ping"]
```
ถ้าลบ `-e` แล้วรหัสผิด healthcheck ยังผ่าน (exit 0) จึงไม่ช่วยจับปัญหารหัสผ่าน

ผลที่ผมตรวจก่อนเขียน (2026-12-02):

| เรื่อง | ผล |
|---|---|
| `docker image inspect redis:8.12.0-trixie` | `Healthcheck=null`, `Volumes=null` (ไม่มี anonymous volume), `Cmd=["redis-server"]` |
| `redis-cli ping` | รหัสถูก exit 0, รหัสผิด **exit 0**, ไม่ส่งรหัส **exit 0** |
| `redis-cli -e ping` | รหัสถูก exit 0, รหัสผิด exit 1, ไม่ส่งรหัส exit 1 |
| `CONFIG GET` ใน compose | `save` ว่าง, `appendonly no`, `maxmemory 67108864` (= 64 MiB), `maxmemory-policy allkeys-lru` |

---

## 4) คำสั่งที่เจ้าของต้องรันเอง และผลที่ควรเห็น

ทุกคำสั่งรันใน **PowerShell** ที่ `D:\order-tracker` บน branch `step-3-redis`
ผลที่ควรเห็นอยู่ที่ `docs/answers/step-3.md` ให้เปิดหลังเขียนคำทำนายและรันเสร็จแล้ว

**ก่อนเริ่ม:**
- เพิ่มบรรทัด `REDIS_PASSWORD=<รหัสใหม่ เฉพาะตัวอักษรกับตัวเลข>` ใน `.env` (และ `REDIS_ADDR`, `REDIS_TEST_ADDR`, `REDIS_TEST_PASSWORD` ตาม `.env.example`) บันทึกเป็น LF
- ถ้า stack ของขั้น 2 ยังรันอยู่ ให้ `docker compose down` ก่อน (RAM)

### 4.1 ตรวจไฟล์ และ build
```powershell
docker compose config --quiet      # ห้ามรันแบบไม่มี --quiet
docker compose build
```
**ทำนายก่อนรัน** (ถ้าลืมเพิ่ม `REDIS_PASSWORD` ใน `.env` จะเห็นอะไร?):

> _(เจ้าของเขียน)_

### 4.2 เปิดทั้งระบบ และดูค่าตั้งของ Redis
```powershell
docker compose up -d --wait
docker compose ps
docker compose logs orders-api
docker compose exec redis redis-cli CONFIG GET maxmemory
docker compose exec redis redis-cli CONFIG GET maxmemory-policy
docker compose exec redis redis-cli CONFIG GET save
```
**ทำนายก่อนรัน** (STATUS ของ 3 บริการ? `maxmemory` เป็นตัวเลขเท่าไร? ทำไม `redis-cli` ไม่ถามรหัส?):

> _(เจ้าของเขียน)_

### 4.3 HIT / MISS
```powershell
curl.exe -i -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":2,\"unitPriceSatang\":35000}]}'
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
Start-Sleep -Seconds 40
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/ffffffffffffffffffffffff
curl.exe -i http://127.0.0.1:8080/orders/not-an-id
```
**ทำนายก่อนรัน** (`X-Cache` ของแต่ละบรรทัด? บรรทัดไหนไม่มี header นี้?):

> _(เจ้าของเขียน)_

### 4.4 ดู key และ TTL ด้วย redis-cli
```powershell
curl.exe -s -o NUL http://127.0.0.1:8080/orders/<id-ที่ได้>
docker compose exec redis redis-cli --scan --pattern "order:*"
docker compose exec redis redis-cli GET order:v1:<id-ที่ได้>
docker compose exec redis redis-cli TTL order:v1:<id-ที่ได้>
Start-Sleep -Seconds 10
docker compose exec redis redis-cli TTL order:v1:<id-ที่ได้>
Start-Sleep -Seconds 25
docker compose exec redis redis-cli TTL order:v1:<id-ที่ได้>
```
ใช้ `--scan` (คำสั่ง SCAN) แทน `KEYS` เพราะ `KEYS` ไล่ทุก key ในคำสั่งเดียวและบล็อก Redis ระหว่างนั้น

**ทำนายก่อนรัน** (TTL สามครั้งได้ค่าประมาณเท่าไร? ค่าสุดท้ายหมายความว่าอะไร?):

> _(เจ้าของเขียน)_

### 4.5 เห็น cache เก่า (stale) ด้วยตัวเอง
หน้าต่างที่ 1:
```powershell
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
```
หน้าต่างที่ 2 (ใช้รหัสผ่าน: พิมพ์เองตอนถูกถาม ไม่ต้องใส่ในคำสั่ง):
```powershell
docker compose exec mongo mongosh -u <ชื่อผู้ใช้ใน .env> -p --authenticationDatabase admin orders
```
ใน mongosh:
```js
db.orders.updateOne({ _id: ObjectId("<id-ที่ได้>") }, { $set: { status: "processed", updatedAt: new Date() } })
exit
```
กลับหน้าต่างที่ 1:
```powershell
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
docker compose exec redis redis-cli TTL order:v1:<id-ที่ได้>
docker compose exec redis redis-cli DEL order:v1:<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
```
ลองอีกรอบโดยไม่ `DEL` แต่รอให้ TTL เป็น `-2` แล้วค่อย GET

**ทำนายก่อนรัน** (`status` และ `X-Cache` หลัง `updateOne` และหลัง `DEL`? ถ้าไม่ `DEL` ต้องรอนานสุดกี่วินาที?):

> _(เจ้าของเขียน)_

### 4.6 Redis ล่ม
```powershell
docker compose stop redis
curl.exe -i -w "time=%{time_total}s`n" http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/readyz
docker compose logs --since 1m orders-api
docker compose start redis
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
```
**ทำนายก่อนรัน** (รหัส, `X-Cache`, เวลาโดยประมาณตอน Redis ปิด? `/readyz` ได้อะไร? log เขียนว่าอะไร?):

> _(เจ้าของเขียน)_

### 4.7 ค่าเสียรูปใน cache
```powershell
docker compose exec redis redis-cli SET order:v1:<id-ที่ได้> not-json EX 30
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
docker compose exec redis redis-cli GET order:v1:<id-ที่ได้>
```
**ทำนายก่อนรัน** (`X-Cache` และรหัส? ค่าใน key หลัง GET?):

> _(เจ้าของเขียน)_

### 4.8 วัดหน่วยความจำ
```powershell
docker stats --no-stream
docker compose exec redis redis-cli INFO memory
$body = '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":1,\"unitPriceSatang\":100}]}'
$ids = 1..200 | ForEach-Object { (curl.exe -s -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body | ConvertFrom-Json).id }
$ids | ForEach-Object { curl.exe -s -o NUL -w "%{http_code} " http://127.0.0.1:8080/orders/$_ }
docker stats --no-stream
docker compose exec redis redis-cli INFO memory
docker compose exec redis redis-cli DBSIZE
docker inspect order-tracker-redis-1 --format "OOMKilled={{.State.OOMKilled}}"
```
อ่านเฉพาะ `used_memory_human`, `used_memory_rss_human`, `mem_not_counted_for_evict` จาก `INFO memory`
**อย่ารัน `docker inspect` แบบไม่ใส่ `--format`** เพราะจะพิมพ์รหัสผ่านใน env และ command ของ container

ค่าที่ผมวัดได้ (2026-12-02, ยิงจาก Python 10 thread: POST 1,000 ครั้ง แล้ว GET แต่ละ id 3 ครั้ง ได้ MISS 1,000 และ HIT 2,000):

| จังหวะ | redis (`docker stats`) | redis `used_memory` | orders-api |
|---|---|---|---|
| ว่าง | 6.391 MiB / 128MiB | 1.67M (rss 24.62M) | 3.938 MiB / 31MiB |
| หลังโหลด (1,001 key) | 6.707 MiB / 128MiB | 1.99M (peak 1.99M) | 10.43 MiB / 31MiB |

`evicted_keys:0`, `OOMKilled=false`, `RestartCount=0` ทั้งสองบริการ
1,000 key ใช้ประมาณ 0.32 MB (ประมาณ 330 bytes ต่อ key) ค่านี้เป็นค่าประมาณจากการวัดครั้งเดียว

ข้อสังเกต (ยังไม่ได้เปลี่ยนค่า รอเจ้าของตัดสินใจ):
- `maxmemory 64mb` (เลือกเอง ไม่ได้วัด) ใหญ่กว่าที่โหลดนี้ใช้มาก ถ้าคำนวณตรงๆ จะเก็บได้ราว 200,000 key ก่อน evict
- `mem_limit 128m` (เลือกเอง ไม่ได้วัด) ห่างจากค่าที่วัดมาก ถ้าใช้กฎ 4 เท่าของขั้น 2 จาก 6.707 MiB จะได้ประมาณ 27m
  แต่ต้องคงไว้มากกว่า `maxmemory` บวก overhead ไม่อย่างนั้น container จะถูก OOM kill ก่อน Redis ได้ evict
  ถ้าจะลด ควรลด `maxmemory` ลงพร้อมกัน
- `used_memory_rss` (24.62M) มากกว่าตัวเลขของ `docker stats` (6.7 MiB) ผมยังอธิบายส่วนต่างนี้จากเอกสารไม่ได้

**ทำนายก่อนรัน** (redis จะใช้หน่วยความจำมากขึ้นเท่าไรหลัง 200 key?):

> _(เจ้าของเขียน)_

### 4.9 เทสต์
```powershell
gofmt -l .
go vet ./...
go test ./...
```
integration test กับ Redis: โหลด `.env` เข้า session ด้วยวิธีในหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
go test -count=1 -v ./internal/rediscache/
docker compose exec redis redis-cli --scan --pattern "test:*"
```
**ข้อควรรู้:** บน Windows ที่ `core.autocrlf=true` ไฟล์ `.go` เดิมใน working tree เป็น CRLF ทำให้ `gofmt -l .` แสดงชื่อไฟล์เดิมทั้งหมด
ผมตรวจเนื้อหาที่ commit (LF) แทนด้วย `git show HEAD:<ไฟล์> | gofmt -l` ทุกไฟล์ `.go` แล้วไม่พบไฟล์ที่ format ผิด
(การแก้ถาวรคือเพิ่ม `*.go text eol=lf` ใน `.gitattributes` ซึ่งอยู่นอกแผน รอเจ้าของตัดสิน)

### 4.10 API เริ่มได้ตอน Redis ปิด
```powershell
docker compose stop redis
docker compose up -d --no-deps --force-recreate orders-api
docker compose logs orders-api
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
docker compose start redis
```
`--no-deps` บอกให้ไม่เริ่ม redis ให้

**ทำนายก่อนรัน**:

> _(เจ้าของเขียน)_

### 4.11 เก็บกวาด (ปล่อย RAM คืน)
```powershell
docker compose down
```
redis ไม่มี volume ข้อมูลใน cache จึงหายทุกครั้งที่ลบ container ส่วน order ยังอยู่ใน volume ของ mongo

---

## 5) อ่านโค้ดแล้วตอบ

ตอบจากไฟล์ใน branch นี้ เฉลยอยู่ที่ `docs/answers/step-3.md`

1. ใน `getOrder` (`orders.go`) ถ้าเปลี่ยนเงื่อนไข `if cacheStatus == cacheMiss` เป็น `if a.cache != nil`
   ตอน `docker compose stop redis` แล้ว GET จะได้รหัสอะไร, `X-Cache` อะไร, และเวลาตอบเปลี่ยนไปประมาณเท่าไร?
   ชี้ค่าที่ใช้คำนวณจาก `config.go`
2. ใน `main.go` ถ้าเปลี่ยน `var cache httpapi.OrderCache` เป็น `var cache *rediscache.Cache` (ส่วนอื่นเหมือนเดิม)
   แล้วรัน `go run` โดยไม่ตั้ง `REDIS_ADDR` `GET /orders/{id}` จะเกิดอะไร? เงื่อนไข `a.cache != nil` ใน handler เป็นจริงหรือเท็จ และทำไม?
3. ใน `compose.yaml` ถ้า `REDIS_PASSWORD` ของ `orders-api` ไม่ตรงกับ `--requirepass` ของ redis
   (เช่น พิมพ์ค่าตรงๆ ผิดในบริการเดียว) `docker compose ps` ของ redis, `/readyz` และ `X-Cache` ของ GET จะเป็นอย่างไร?
   ไล่จาก `cache.go` ว่า error ไปจบที่ case ไหนใน `getOrder`
4. ถ้ามีคนสั่ง `redis-cli SET order:v1:<id A> '<JSON ที่ถูกต้องของ order B>'` แล้วเรียก `GET /orders/<id A>`
   จะได้ข้อมูลของ order ไหน, `X-Cache` อะไร, และหลังจากนั้นค่าใน key นี้เป็นอะไร? ชี้บรรทัดใน `cache.go`
5. TTL ที่เห็นใน 4.4 เริ่มที่ 30 ทั้งที่ `compose.yaml` ไม่มี `CACHE_TTL` ค่านี้มาจากไหน?
   ถ้าเพิ่ม `CACHE_TTL: 0s` ใน `environment:` ของ `orders-api` แล้ว `up -d` จะเกิดอะไรกับ container นี้?
