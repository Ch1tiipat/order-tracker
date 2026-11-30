# Walkthrough ขั้นที่ 2: Docker + compose

branch: `step-2-compose` (แตกจาก `main` ที่ `9452e56`) · commit แยกตามรอบ 2a–2f (ดู `git log --oneline main..step-2-compose`)

**สิ่งที่ต่างจากแผน:** ตอนเริ่ม `main` บนเครื่องยังอยู่ที่ `ec750cb` เพราะยังไม่ได้ดึง merge ของ PR #1 ลงมา
ผมจึงสั่ง `git fetch` แล้ว `git merge --ff-only origin/main` (ขยับ `main` ไปข้างหน้าเฉยๆ ไม่สร้าง commit ใหม่) แล้วจึงแตก branch จาก `9452e56`

---

## 1) ไฟล์ที่เปลี่ยนและหน้าที่

| ไฟล์ | หน้าที่ |
|---|---|
| `Dockerfile` | build แบบ 2 stage: `build` (มี Go) คอมไพล์ binary ส่วน stage สุดท้าย (distroless) มีแค่ binary และรันด้วย uid 65532 |
| `.dockerignore` | allowlist: ส่งเข้า build context เฉพาะ `go.mod`, `go.sum`, `cmd/`, `internal/` (ไม่รวม `*_test.go`) |
| `compose.yaml` | บริการ `mongo` และ `orders-api` รวมทั้ง healthcheck, `depends_on`, พอร์ต 127.0.0.1, named volume, `mem_limit`, `stop_grace_period` |
| `.env.example` | อธิบายกติกาของ compose เทียบกับ `docker run --env-file` และข้อห้ามเรื่องอักขระในรหัสผ่าน ไม่มีตัวแปรใหม่ |
| `README.md` | หัวข้อ "รันทั้งระบบด้วย docker compose" และ Known limitations ใหม่ |
| `docs/answers/step-2.md` | ผลที่ควรเห็น และเฉลย |

ไม่ได้แก้โค้ด Go

---

## 2) Flow การทำงานตามลำดับ

### `docker compose build` (orders-api)
1. Docker อ่าน `.dockerignore` แล้วส่งเฉพาะไฟล์ที่อนุญาตเป็น build context (`.env` ไม่ถูกส่ง)
2. stage `build`: `COPY go.mod go.sum` แล้ว `go mod download` (Docker จะ cache ชั้นนี้ไว้)
3. `COPY cmd/ internal/` แล้ว `CGO_ENABLED=0 go build` ได้ binary แบบ static ที่ `/out/orders-api`
4. stage สุดท้ายเริ่มจาก distroless ใหม่ทั้งหมด แล้ว `COPY --from=build` มาแค่ binary ตัวเดียว ทั้ง Go toolchain และ source code ไม่ติดมา

### `docker compose up -d --wait`
1. compose อ่าน `.env` เพื่อแทนค่า `${...}` ใน `compose.yaml` ถ้าตัวแปรใดว่าง `${VAR:?…}` จะหยุดพร้อมข้อความทันที
2. สร้าง network `order-tracker_default` และ volume `order-tracker_mongo-data` (ถ้ายังไม่มี)
3. เริ่ม `mongo`:
   - entrypoint ของ image เห็นว่า `/data/db` ว่าง จึงสร้างผู้ใช้ root จาก `MONGO_INITDB_ROOT_*`
   - entrypoint เปลี่ยนผู้ใช้เป็น `mongodb` ด้วย `gosu` แล้วรัน `mongod --wiredTigerCacheSizeGB 0.5 --auth --bind_ip_all`
4. healthcheck รัน `mongosh … db.adminCommand('ping')`
   - ช่วง `start_period` (30s) รันทุก 2s (`start_interval`) หลังจากนั้นรันทุก 10s
   - ผลที่วัดได้: exit code ของ 3 รอบแรกคือ `1 0 0` รอบแรกล้มเพราะ mongod ยังไม่พร้อม
5. เมื่อ `mongo` เป็น `healthy` แล้ว compose จึงเริ่ม `orders-api` (เพราะ `condition: service_healthy`)
6. `orders-api` อ่าน `MONGO_URI=mongodb://…@mongo:27017/?authSource=admin`
   - DNS ภายในของ compose แปลชื่อ `mongo` เป็น IP ของ container
   - ใช้พอร์ต 27017 ของ container ไม่ใช่พอร์ตที่ publish ไว้บนเครื่อง
7. `--wait` คืนคำสั่งเมื่อทุกบริการ running หรือ healthy

### `docker compose stop orders-api`
1. Docker ส่ง SIGTERM ไปที่ PID 1 ซึ่งคือ `/orders-api` เอง (เพราะ ENTRYPOINT เป็นแบบ exec)
2. `signal.NotifyContext` ใน `main.go` จับสัญญาณได้ แล้ว log `shutdown signal received`
3. `server.Shutdown` → `client.Disconnect` → log `orders-api stopped cleanly` แล้วจบด้วย exit 0
4. ถ้าแอปยังไม่จบภายใน 15s (`stop_grace_period`) Docker จะส่ง SIGKILL

---

## 3) บรรทัดสำคัญพร้อมคำอธิบาย

**`.dockerignore`**
```
*
!go.mod
```
บรรทัด `*` ตัดทุกไฟล์ออกก่อน แล้วบรรทัด `!…` ค่อยเปิดเฉพาะที่ต้องใช้
ไฟล์ลับที่สร้างทีหลัง (เช่น `.env.local`) จึงไม่หลุดเข้า context เอง ถ้าลบบรรทัด `*` ทิ้ง ทุกไฟล์รวม `.env` จะถูกส่งให้ Docker builder
ผลที่ตรวจจริง: ใน `/src` ของ stage `build` มีแค่ไฟล์ `.go` ที่ไม่ใช่เทสต์ กับ `go.mod`/`go.sum` และจำนวนไฟล์ `.env*` เป็น `0`

**`Dockerfile`**
```dockerfile
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
```
แยก copy เพื่อใช้ cache ถ้าแก้แค่ไฟล์ `.go` ชั้น `go mod download` จะไม่ถูกรันซ้ำ

```dockerfile
RUN CGO_ENABLED=0 go build -o /out/orders-api ./cmd/orders-api
```
ถ้าไม่ปิด CGO binary อาจต้องใช้ libc แบบ dynamic ซึ่งอิมเมจ `static` ไม่มี (ที่มา: ตัวอย่าง Go ใน https://github.com/GoogleContainerTools/distroless)

```dockerfile
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87…
```
digest นี้ได้จากคำสั่ง `docker buildx imagetools inspect gcr.io/distroless/static-debian13:nonroot` ที่รันจริงเมื่อ 2026-11-30 เป็น digest ของ index (รวมหลายสถาปัตยกรรม)

```dockerfile
USER 65532:65532
ENTRYPOINT ["/orders-api"]
```
- 65532 คือค่า `.Config.User` ของอิมเมจ distroless ที่อ่านด้วย `docker image inspect` (README ของ distroless ไม่ได้บอกเลขนี้)
- ENTRYPOINT ต้องเป็นแบบ exec (JSON list) เพราะอิมเมจไม่มี `/bin/sh`

**`compose.yaml`: mongo**
```yaml
test: ["CMD", "mongosh", "--quiet", "--eval", "db.adminCommand('ping')"]
```
- ไม่ใส่รหัสผ่านใน healthcheck เพราะทดสอบแล้วว่า `ping` ใช้ได้โดยไม่ login (ได้ `{ ok: 1 }`)
- คำสั่งที่ต้องมีสิทธิ์ เช่น `listDatabases` ถูกปฏิเสธด้วย `MongoServerError: Command listDatabases requires authentication`
- ผลนี้ยืนยันด้วยว่าเปิด auth อยู่ (process เห็น `--auth`)
- เอกสารของ `ping` ไม่ได้พูดเรื่อง auth ข้อนี้จึงมาจากการรันจริงเท่านั้น

```yaml
mem_limit: 1g
```
ค่านี้**ไม่ได้มาจากเอกสารหรือการวัด** เป็นค่าเริ่มที่เจ้าของเลือก (แคช 0.5 GiB + 185.9 MiB ที่วัดได้ในขั้น 1 แล้วเผื่อขึ้น)

**`compose.yaml`: orders-api**
```yaml
MONGO_URI: mongodb://${MONGO_INITDB_ROOT_USERNAME:?…}:${MONGO_INITDB_ROOT_PASSWORD:?…}@mongo:27017/?authSource=admin
```
ใช้ตัวแปรชุดเดียวกับ `mongo` รหัสผ่านจึงอยู่ที่เดียว ไม่ใช้ `env_file: .env` เพราะ `MONGO_URI` ใน `.env` ชี้ `127.0.0.1`

```yaml
depends_on:
  mongo:
    condition: service_healthy
```
รอจน healthcheck ผ่าน ไม่ได้แค่รอให้ container เริ่ม

```yaml
stop_grace_period: 15s
mem_limit: 31m
```
- 15s มากกว่า `SHUTDOWN_TIMEOUT` (10s)
- 31m = 4 × 7.621 MiB ซึ่งเป็นค่าที่วัดได้ ปัดขึ้นเป็น MiB เต็ม

**ที่มาที่ตรวจแล้ว**
- คีย์ใน compose (`healthcheck`, `depends_on.condition`, `ports` แบบมี host IP, `mem_limit`): https://docs.docker.com/reference/compose-file/workload-spec/ และ https://docs.docker.com/reference/compose-file/container-spec/
- `${VAR:?err}` และการอ่าน `.env`: https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/
- ชื่อ service ใช้เป็น hostname และใช้ `CONTAINER_PORT` ระหว่างบริการ: https://docs.docker.com/compose/how-tos/networking/
- `down -v` ลบ named volume: https://docs.docker.com/reference/cli/docker/compose/down/
- `--wait`: https://docs.docker.com/reference/cli/docker/compose/up/
- multi-stage: https://docs.docker.com/build/building/multi-stage/ · `.dockerignore`: https://docs.docker.com/build/concepts/context/#dockerignore-files

**สิ่งที่ยืนยันด้วยคำสั่งแทนเอกสาร**

| เรื่อง | คำสั่ง | ผล |
|---|---|---|
| แท็ก `mongo:9.0.8-resolute` มีอยู่จริง | `docker pull mongo:9.0.8-resolute` และ `mongod --version` | pull สำเร็จ, `db version v9.0.8` |
| แท็ก `golang:1.27.4-trixie` มีอยู่จริง | `docker run --rm golang:1.27.4-trixie go version` | `go1.27.4 linux/amd64` |
| image mongo มี mongosh | `docker run --rm mongo:9.0.8-resolute mongosh --version` | `2.14.2` |
| image mongo ไม่มี HEALTHCHECK ในตัว | `docker image inspect … {{json .Config.Healthcheck}}` | `null` |
| mongod รันด้วยผู้ใช้ที่ไม่ใช่ root | `ps -o user= -p 1` ใน container | `mongodb` (entrypoint ใช้ `exec gosu mongodb` บรรทัด 22) |
| `mem_limit` มีผลจริง | `docker inspect … {{.HostConfig.Memory}}` และ `docker stats` | mongo 1073741824 / `1GiB`, api 32505856 / `31MiB` |
| ค่าตั้งต้นของ `stop_grace_period` คือ 10s | — | **ยังไม่ยืนยัน** ส่วนนี้ของหน้าเอกสารถูกตัด ไม่ได้อ่านคำต่อคำ เราตั้ง 15s เองจึงไม่ขึ้นกับค่าตั้งต้น |
| `mongosh -p` แบบไม่ใส่ค่าจะถามรหัส | — | **ยังไม่ยืนยัน** มีแต่จากบทสรุปของหน้าเอกสาร ให้เจ้าของทดสอบเองใน 4.5 |
| compose ตัด `\r` ท้ายบรรทัดของ `.env` หรือไม่ | (2026-11-30) โปรเจกต์ชั่วคราวนอก repo มี `.env` = `X=abc\r\n` (อ่านผ่าน `${X}`) และ `env_file` = `Y=abc\r\n` ใช้ `docker compose up` กับ container ที่รัน `printf %s "$X_INTERP" \| od -c` | ตัด `\r` ทั้งสองทาง ทั้งคู่ได้ `len=3` เป็น `a b c` (Compose v5.7.1) ทดสอบแค่ `docker compose` ไม่ได้ทดสอบ `docker run --env-file` จึงยังแนะนำให้บันทึกเป็น LF |

**ผลตรวจเพิ่มภายใต้โหลด (2026-11-30)**

| เรื่อง | คำสั่งและเงื่อนไข | ผล |
|---|---|---|
| api ภายใต้ request พร้อมกัน | `curl.exe --parallel --parallel-max N` ยิง `POST /orders` (body เดียวกับ 4.6) ระดับละ 1,000 ครั้ง ที่ N=10 และ N=50 ระหว่างยิงเก็บ `docker stats --no-stream` | N=10: `201` ×1000 ใช้เวลา 0.32s, N=50: `201` ×1000 ใช้เวลา 0.31s ค่า MEM สูงสุดที่เก็บได้ของ api คือ 9.621MiB และ 11.15MiB (limit 31MiB) ส่วน mongo คือ 200.8MiB และ 201.7MiB `OOMKilled=false` `RestartCount=0` **ข้อควรระวัง:** `docker stats --no-stream` ใช้เวลาประมาณ 2–3s ต่อครั้ง ซึ่งนานกว่าเวลายิง จึงอาจไม่ได้ค่าสูงสุดจริงระหว่างยิง |
| mongo กับข้อมูล 200,000 เอกสาร | ฐาน `loadtest` แยกต่างหาก ใช้ `insertMany` 20 ครั้ง ครั้งละ 10,000 เอกสาร (4.0s) ตามด้วย `$group` ที่สแกนทั้ง collection แล้ว drop ฐาน | collection `size` 34,356,000 bytes, ใน cache 47,412,830 bytes จาก `maximum bytes configured` 536,870,912 (= 0.5 GiB) `docker stats` ของ mongo เพิ่มจาก 201.6MiB เป็น 277.2MiB (limit 1GiB) `OOMKilled=false` หลัง drop ยังเป็น 277.3MiB |
| `down -v` แล้ว init ใหม่ | `docker compose down -v` ต่อด้วย `docker compose up -d --wait` | volume ถูกลบแล้วสร้างใหม่ `up --wait` เสร็จใน 6.2s `/readyz` ได้ `200` `POST` ได้ `201` login ด้วย mongosh ได้ role `root` ใน `admin` และ `countDocuments()` ได้ 1 |

---

## 4) คำสั่งที่เจ้าของต้องรันเอง และผลที่ควรเห็น

ทุกคำสั่งรันใน **PowerShell** ที่ `D:\order-tracker` บน branch `step-2-compose`
ผลที่ควรเห็นอยู่ที่ `docs/answers/step-2.md` เปิดหลังจากเขียนคำทำนายและรันเสร็จแล้ว

**ก่อนเริ่ม (RAM):** ถ้า `orders-mongo-test` ของขั้น 1 ยังรันอยู่ ให้ `docker stop orders-mongo-test` ก่อน เพราะใช้พอร์ต 27017 เหมือนกัน
`.env` ใช้ตัวเดิมจากขั้น 1 ได้ แต่ถ้ารหัสผ่านมี `@ : / ? # [ ] %` ต้องเปลี่ยนก่อน (ดู Known limitations)

### 4.1 ตรวจไฟล์ และ build

```powershell
docker compose config --quiet      # ห้ามรันแบบไม่มี --quiet
docker compose build
docker image ls order-tracker/orders-api
docker image inspect order-tracker/orders-api:step2 --format "User={{.Config.User}} Entrypoint={{json .Config.Entrypoint}}"
```

**ทำนายก่อนรัน** (`config --quiet` แสดงอะไรถ้า `.env` ครบ? อิมเมจขนาดประมาณเท่าไร ใหญ่หรือเล็กกว่าอิมเมจ `golang:1.27.4-trixie` มาก? `User` เป็นค่าอะไร?):

> _(เจ้าของเขียน)_

### 4.2 เปิดทั้งระบบ

```powershell
docker compose up -d --wait
docker compose ps
docker compose logs orders-api
```

**ทำนายก่อนรัน** (คอลัมน์ STATUS ของสองบริการต่างกันอย่างไร และทำไม? คอลัมน์ PORTS ขึ้นต้นด้วยอะไร?):

> _(เจ้าของเขียน)_

### 4.3 ยิง request ตามสัญญา

```powershell
curl.exe -i http://127.0.0.1:8080/readyz
curl.exe -i -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":2,\"unitPriceSatang\":35000}]}'
curl.exe -i http://127.0.0.1:8080/orders/<id-ที่ได้>
curl.exe -i http://127.0.0.1:8080/orders/not-an-id
curl.exe -i http://127.0.0.1:8080/orders/000000000000000000000000
```

**ทำนายก่อนรัน** (แต่ละบรรทัดได้รหัสอะไร?):

> _(เจ้าของเขียน)_

### 4.4 graceful shutdown ใน container

```powershell
docker compose stop orders-api
docker compose logs orders-api
docker compose start orders-api
```

**ทำนายก่อนรัน** (log 2 บรรทัดสุดท้ายคืออะไร? คำสั่ง stop ใช้เวลาประมาณ 15 วินาทีหรือน้อยกว่านั้นมาก?):

> _(เจ้าของเขียน)_

### 4.5 ดูข้อมูลด้วย mongosh (ใช้รหัสผ่าน: พิมพ์เองตอนถูกถาม ไม่ต้องใส่ในคำสั่ง)

```powershell
docker compose exec mongo mongosh -u <ชื่อผู้ใช้ใน .env> -p --authenticationDatabase admin orders
```
ใน mongosh:
```js
db.orders.countDocuments()
db.orders.find().sort({ createdAt: -1 }).limit(1)
exit
```
ถ้าระบบไม่ถามรหัส แต่ error แทน ให้จดข้อความไว้ (ข้อนี้ผมยังยืนยันจากเอกสารไม่ได้)

**ทำนายก่อนรัน** (`totalSatang` เก็บเป็นชนิดอะไรใน mongosh: `70000` เฉยๆ หรือมีอะไรครอบ? `_id` แสดงเป็นอะไร?):

> _(เจ้าของเขียน)_

### 4.6 วัดหน่วยความจำ

```powershell
docker stats --no-stream
$body = '{\"items\":[{\"sku\":\"BOOK-001\",\"qty\":1,\"unitPriceSatang\":100}]}'
1..200 | ForEach-Object { curl.exe -s -o NUL -w "%{http_code} " -X POST http://127.0.0.1:8080/orders -H "Content-Type: application/json" --data-raw $body }
docker stats --no-stream
docker inspect order-tracker-orders-api-1 --format "OOMKilled={{.State.OOMKilled}}"
```
คำสั่ง `docker inspect` บรรทัดสุดท้ายใช้ `--format` ดึงเฉพาะ field เดียว **อย่ารัน `docker inspect` แบบไม่ใส่ `--format`** เพราะจะพิมพ์รหัสผ่านใน env ออกมา

ค่าที่ผมวัดได้ (2026-11-30) ใช้เทียบ:

| จังหวะ | mongo | orders-api |
|---|---|---|
| ขั้น 1 ตอนว่าง (`docker run`) | 185.9 MiB | – |
| ขั้น 2 เปิดแต่ mongo, ยังไม่มีข้อมูล | 214.9 MiB / 1GiB | – |
| มี 1 order, api ยังไม่มี limit | 219.1 MiB | 3.277 MiB |
| หลัง POST 200 ครั้ง (api ไม่มี limit) | 219.5 MiB | 7.621 MiB |
| ตั้ง api 31m แล้ว POST อีก 200 ครั้ง | 219.0 MiB | 7.602 MiB / 31MiB, `OOMKilled=false`, ได้ 201 ครบ 200 ครั้ง |

**ทำนายก่อนรัน** (mongo ของคุณจะใช้หน่วยความจำมากกว่า 185.9 MiB ไหม? ลองเดาว่าส่วนต่างมาจากอะไรบ้าง):

> _(เจ้าของเขียน)_

### 4.7 ข้อมูลอยู่รอดหลัง down ไหม

```powershell
docker compose down
docker volume ls --filter name=mongo-data
docker compose up -d --wait
curl.exe -i http://127.0.0.1:8080/orders/<id จาก 4.3>
```

**ทำนายก่อนรัน**:

> _(เจ้าของเขียน)_

### 4.8 integration test ของขั้น 1 กับ mongo ใน compose

โหลด `.env` เข้า session ด้วยคำสั่งในหัวข้อ 4.4 ของ `walkthrough-1.md` แล้วรัน:
```powershell
go test -v ./internal/mongorepo/
```
(ผมไม่ได้รันข้อนี้ เพราะต้องโหลดรหัสผ่านจาก `.env` ส่วน `go test ./...` แบบไม่มีฐานข้อมูลผ่านทุกแพ็กเกจ)

### 4.9 เก็บกวาด (ปล่อย RAM คืน)

```powershell
docker compose down        # เก็บข้อมูลไว้
# หรือ
docker compose down -v     # ลบข้อมูลทิ้งทั้งหมด ใช้เมื่อต้องการเริ่มใหม่ หรือเปลี่ยนรหัสผ่าน
```

---

## 5) อ่านโค้ดแล้วตอบ

ตอบจากไฟล์ใน branch นี้ เฉลยอยู่ที่ `docs/answers/step-2.md`

1. ใน `compose.yaml` ถ้าลบ `environment:` ของ `orders-api` ทิ้ง แล้วใส่ `env_file: .env` แทน
   `/healthz`, `/readyz` และ `POST /orders` จะได้รหัสอะไร?
   ชี้ว่าค่าไหนใน `.env` ทำให้เป็นแบบนั้น และอ้างคอมเมนต์ใน `main.go` ที่อธิบายว่าทำไม container ยังไม่ล้มตอนเริ่ม
   แล้วถ้าใส่ `env_file: .env` **เพิ่ม** โดยคง `environment:` ไว้ API จะใช้ `MONGO_URI` ตัวไหน?
2. ใน `Dockerfile` ถ้าเปลี่ยน `ENTRYPOINT ["/orders-api"]` เป็น `ENTRYPOINT /orders-api` (shell form) จะเกิดอะไรตอน `docker compose up`?
   ถ้าย้ายไปใช้อิมเมจที่มี `/bin/sh` แล้ว `docker compose stop orders-api` จะต่างจากผลใน 4.4 อย่างไร (นึกถึง PID 1 กับ `stop_grace_period`)?
3. ใน `Dockerfile` ถ้าแก้แค่ `internal/httpapi/orders.go` แล้ว `docker compose build` ใหม่ ขั้นไหนบ้างที่ใช้ cache และขั้นไหนรันใหม่?
   ถ้ารวม `COPY go.mod go.sum ./` กับ `COPY cmd/ internal/` เป็นคำสั่ง `COPY . .` บรรทัดเดียว (และแก้ `.dockerignore` ให้ส่งไฟล์เหล่านั้น) ผลจะต่างจากเดิมอย่างไร?
4. healthcheck ของ `mongo` ไม่มี `-u`/`-p` แต่ยังเป็น `healthy` ทำไม?
   ถ้าเปลี่ยน `--eval` เป็น `db.adminCommand('listDatabases')` `orders-api` จะเริ่มไหม? ไล่ตาม `depends_on` และค่า `retries`
5. ถ้าเจ้าของแก้ `MONGO_INITDB_ROOT_PASSWORD` ใน `.env` เป็นค่าใหม่ แล้วสั่ง `docker compose up -d` (ไม่ได้ `down -v`)
   `mongo` ยัง healthy ไหม? `/readyz` ของ API ได้รหัสอะไร? อธิบายจาก `compose.yaml` ว่าค่าใหม่ไปถึงบริการไหน และไม่ถึงบริการไหน
