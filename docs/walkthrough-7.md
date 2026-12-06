# Walkthrough ขั้นที่ 7: README Quick start + smoke test

ขอบเขตของขั้นนี้มีสองงาน: (1) Quick start ใน README ให้คนที่ไม่เคยเห็นโปรเจกต์ clone แล้วรันตามได้
(2) smoke test คำสั่งเดียวที่พิสูจน์ว่า orders-api, orders-worker, MongoDB, Redis และ Kafka ทำงานต่อกันครบ
ไม่แตะโค้ด Go ไม่ทำ CI และไม่ทำ 4b

## 1) ไฟล์ที่เปลี่ยนและหน้าที่

| ไฟล์ | หน้าที่ |
|---|---|
| `scripts/smoke-test.sh` (ใหม่) | ยิง HTTP ไปที่ api (8080) และ worker (8081) ตามลำดับขั้น 0, a–e ผ่านครบได้ exit 0 ล้มได้ exit 1 พร้อมชื่อขั้น |
| `README.md` | เพิ่มหัวข้อ "เริ่มต้นใช้งาน (Quick start)" ก่อนหัวข้อสัญญา ไม่ย้ายหัวข้อเดิม |
| `docs/walkthrough-7.md`, `docs/answers/step-7.md` | ไฟล์นี้และเฉลย |

`.gitattributes` มี `*.sh text eol=lf` อยู่แล้ว สคริปต์จึงเป็น LF โดยไม่ต้องแก้

## 2) Flow ของ smoke test ตามลำดับ

1. **setup:** ตรวจว่า `SMOKE_POLL_TIMEOUT` เป็นจำนวนเต็มบวก สร้างโฟลเดอร์ชั่วคราวด้วย `mktemp -d` และ `trap` ลบตอนจบ
2. **ขั้น 0:** `/healthz` ของ api และ worker ถ้าต่อไม่ได้ บอกให้รัน `docker compose up` ก่อน
3. **ขั้น a:** `/readyz` ของทั้งสองตัวต้องได้ 200 (ทั้งสองตัว ping MongoDB)
4. **ขั้น b:** `POST /orders` ต้องได้ 201, `Location` ตรงรูปแบบ `/orders/<hex 24 ตัว>` และ `id` ใน body ตรงกับ Location
5. **ขั้น c:** GET ซ้ำทุก 0.5 วินาทีจนสถานะเป็น `processed` ภายใน `SMOKE_POLL_TIMEOUT` (ค่าตั้งต้น 40)
6. **ขั้น d:** GET ต่อสูงสุด 5 ครั้ง ต้องเห็น `X-Cache` เป็น `MISS` แล้วตามด้วย `HIT` ติดกัน ถ้าเจอ `BYPASS` ล้มทันที
7. **ขั้น e:** GET id `000000000000000000000000` ต้องได้ 404

## 3) บรรทัดสำคัญพร้อมคำอธิบาย

- `set -u` ไม่ใช้ `set -e`: ตัวแปรที่สะกดผิดทำให้หยุดทันที แต่ผลของ curl ตรวจเองทุกครั้ง เพื่อพิมพ์ว่าล้มที่ขั้นไหน
- `CURL_OPTIONS=(--silent --show-error --connect-timeout 2 --max-time 5)`: ทุก request มี timeout จึงไม่ค้างเงียบ
  `--show-error` ทำให้ยังเห็นข้อความ error ของ curl แม้ใส่ `--silent`
- `request()`: เก็บ header ลงไฟล์ (`-D`) body ลงไฟล์ (`-o`) และรหัสสถานะลง `$http_code` (`-w '%{http_code}'`)
  ค่าที่ฟังก์ชันคืนคือ exit code ของ curl ซึ่งเป็น 0 เมื่อได้คำตอบ HTTP ไม่ว่ารหัสสถานะอะไร
- `header_value()`: ตัด `\r` ท้ายบรรทัด header ก่อนเทียบค่า
- `json_string_field()`: ใช้ `grep -o` กับ `sed` แทน JSON parser เพราะ Git Bash ไม่มี `jq`
  ข้อจำกัด: ใช้ได้เพราะ `encoding/json` ของ Go เขียน JSON แบบไม่มีช่องว่าง
- คอมเมนต์ของขั้น c: อธิบายว่าทำไม timeout ต้องยาวกว่า `CACHE_TTL` (race ของ cache เก่า)
- คอมเมนต์ของขั้น d: อธิบายว่าทำไมต้องทำหลังขั้น c และทำไมนับคำตอบสุดท้ายของขั้น c ด้วย

## 4) คำสั่งที่เจ้าของต้องรันเอง และผลที่ควรเห็น

รันใน Git Bash ที่โฟลเดอร์โปรเจกต์ หลัง `docker compose up -d --build --wait`

### 4.1 ปกติ

```bash
bash scripts/smoke-test.sh
echo "exit code: $?"
```

ทำนายก่อนรัน (เขียนเองก่อนรัน): exit code เท่าไร และขั้น c ใช้เวลาประมาณเท่าไร

ผลที่ควรเห็น: ทุกขั้นขึ้น `ผ่าน` บรรทัดสุดท้าย `ผ่านครบทุกขั้น` และ exit code `0`

### 4.2 ทำให้พังโดยตั้งใจ

แต่ละข้อ: หยุดบริการ รัน smoke test ดูขั้นที่ล้มและ exit code แล้วเปิดบริการกลับและรัน smoke test ซ้ำให้ผ่าน

```bash
docker compose stop orders-worker   # (ก)
bash scripts/smoke-test.sh; echo "exit code: $?"
docker compose start orders-worker

docker compose stop kafka           # (ก2)
bash scripts/smoke-test.sh; echo "exit code: $?"
docker compose start kafka

docker compose stop redis           # (ข)
bash scripts/smoke-test.sh; echo "exit code: $?"
docker compose start redis

bash scripts/smoke-test.sh; echo "exit code: $?"
```

ทำนายก่อนรัน (เขียนเองก่อนรัน): แต่ละข้อจะล้มที่ขั้นไหน และขั้นไหนบ้างที่ยังผ่าน

ผลที่ควรเห็น: ทั้งสามข้อได้ exit code `1` และบรรทัดที่ขึ้นต้นด้วย `[ขั้น] ล้ม:` ข้อ (ก2) ทิ้ง order ที่ค้าง `pending` ไว้ 1 รายการ

### 4.3 ทดสอบ README จากศูนย์

ทำตามหัวข้อ Quick start ทีละบรรทัดในโฟลเดอร์ใหม่ที่**ไม่ได้ชื่อ `order-tracker`**
เพราะ compose ตั้งชื่อ project ตามชื่อโฟลเดอร์ ถ้าชื่อซ้ำ project ใหม่จะใช้ volume เดิมที่มีรหัสผ่านเดิม
ก่อนเริ่มต้อง `docker compose down` (ไม่ใส่ `-v`) ที่โฟลเดอร์เดิม เพราะพอร์ตชนกัน

## 5) อ่านโค้ดแล้วตอบ

ตอบจาก `scripts/smoke-test.sh` เท่านั้น เฉลยอยู่ที่ `docs/answers/step-7.md`

1. ในขั้น d ตัวแปร `previous_x_cache` เริ่มจาก `last_x_cache` ของขั้น c ไม่ใช่ค่าว่าง
   ถ้าแก้ให้เริ่มจากค่าว่าง แล้ว GET ครั้งแรกของขั้น d ได้ `HIT` จะเกิดอะไรกับผลของขั้น d
2. ถ้าลบ `tr -d '\r' <"$headers_file" |` ออกจาก `header_value()` (ให้ grep อ่านไฟล์ตรงๆ) ขั้นไหนจะล้มเป็นขั้นแรก และเพราะอะไร
3. ถ้าแก้ `--max-time 5` เป็น `--max-time 1` แล้วรันตอนที่ Kafka หยุดอยู่ ขั้นไหนจะล้ม ข้อความเป็นอะไร
   และใน MongoDB จะมี order ใหม่เกิดขึ้นหรือไม่
