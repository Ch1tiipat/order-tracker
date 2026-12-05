# บันทึกการตัดสินใจ (decisions)

> **ร่างโดย Claude Code** เจ้าของต้องอ่านแล้วเขียนช่อง "เหตุผล (คำของเจ้าของ)" เองทุกข้อ
> ช่อง "เหตุผลที่ agent เสนอ" เป็นแค่ข้อเสนอตอนวางแผน ไม่ใช่คำอธิบายของเจ้าของ
>
> ชื่อ D1, D2, … ซ้ำกันได้ในแต่ละขั้น จึงเขียนเลขขั้นนำหน้าเสมอ เช่น "ขั้น 3 / D4"

---

## ขั้น 3 (ย้อนบันทึก)

ขั้น 3 ไม่ได้มีไฟล์นี้ ชื่อ F1 และ D4 อยู่แค่ในคอมเมนต์ของโค้ด สองข้อนี้จึงเขียนย้อนหลังจากโค้ด
(ไม่ได้บันทึกวันที่ตัดสินใจไว้ ทั้งสองข้ออยู่ในโค้ดตั้งแต่ PR #4 ของขั้น 3)

### ขั้น 3 / F1: `/readyz` ไม่เช็ก Redis
- **ตัดสินใจ:** `/readyz` ping MongoDB อย่างเดียว
- **อยู่ในโค้ดที่:** `internal/httpapi/router.go` (คอมเมนต์ของ `readyz`)
- **เหตุผลที่ agent เสนอ:** Redis เป็นแค่ cache ถ้า Redis ล่ม API ยังตอบจาก MongoDB ได้ (`X-Cache: BYPASS`)
  ถ้านับ Redis ด้วย Redis ล่มจะทำให้ API ถูกถอดจากการรับงานทั้งที่ยังทำงานได้
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 3 / D4: ไม่ cache คำตอบ 404
- **ตัดสินใจ:** `GET /orders/{id}` ที่ได้ 404 ไม่เขียนลง Redis
- **อยู่ในโค้ดที่:** `internal/httpapi/orders.go` (`getOrder`)
- **เหตุผลที่ agent เสนอ:** คอมเมนต์ในโค้ดบอกแค่ว่า "404 is not cached (decision D4)" ไม่ได้บอกเหตุผล
  ผมจึงไม่เดาเหตุผลเดิมแทนเจ้าของ ผลที่ตามมาจดไว้ใน Known limitations แล้ว: id ที่ไม่มีจริงไปถึง MongoDB ทุกครั้ง
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

---

## ขั้น 4 (เจ้าของอนุมัติแผน 2026-12-04 Asia/Bangkok)

เจ้าของรับข้อเสนอทั้งหมดในแผนขั้น 4 พร้อมเงื่อนไขที่บันทึกไว้ในแต่ละข้อ

### ขั้น 4 / D1: publisher, จุดที่เรียก และ timeout
- **ตัดสินใจ:**
  - interface `EventPublisher` ใน `internal/httpapi/router.go` ถ้าเป็น nil แปลว่าปิด (`KAFKA_BROKERS` ว่าง)
  - เรียกหลัง `repo.Create` สำเร็จ และก่อนตอบ 201
  - ใช้ `context.WithoutCancel(r.Context())` และ `KAFKA_TIMEOUT` ค่าตั้งต้น 2s (ยังไม่ได้วัด)
  - `Murmur2Balancer`, `RequireAll`, `BatchSize: 1`
- **ย้อนยาก:** เปลี่ยน balancer ทีหลังทำให้ order เดิมย้าย partition
- **เหตุผลที่ agent เสนอ:**
  - client ตัดการเชื่อมต่อไม่ควรยกเลิก event ของ order ที่บันทึกแล้ว
  - ค่าตั้งต้นของ kafka-go คือ round-robin กับ `RequireNone` ซึ่งไม่ตรงสัญญา
  - murmur2 ตรงกับ client ภาษา Java
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D2: ข้อความเสียและ Matched=0
- **ตัดสินใจ:**
  - ข้อความที่ประมวลผลไม่ได้เลย (JSON พัง, version ไม่รู้จัก, id ผิด): log แล้ว commit
  - MongoDB error: ลองข้อความเดิมซ้ำโดยเพิ่มเวลารอทีละเท่า ไม่ commit และไม่ข้าม
  - Matched=0: เรียก `Exists` เพิ่มเพื่อแยก log ว่าเป็น "already processed" หรือ "not found"
- **เหตุผลที่ agent เสนอ:**
  - ไม่มี DLQ ถ้าไม่ข้ามข้อความพิษ partition จะติดตลอดไป
  - commit offset ที่ใหม่กว่าจะนับข้อความที่ล้มเหลวว่าเสร็จแล้วด้วย
  - `Exists` อ่านหลังการเขียนจบแล้ว จึงไม่ใช่การอ่านแล้วค่อยเขียน
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D3: ลบ key ใน Redis
- **ตัดสินใจ:**
  - ลบทุกครั้งหลังอัปเดต แม้ event ซ้ำ
  - ถ้าลบไม่สำเร็จ ให้ log warn แล้ว commit และพึ่ง `CACHE_TTL`
  - interface `CacheInvalidator` อยู่ใน `internal/worker` โดยไม่แตะ `httpapi.OrderCache`
- **เหตุผลที่ agent เสนอ:**
  - cache เป็นของเสริม ไม่ควรทำให้การประมวลผลทั้งหมดหยุด
  - API ไม่ได้ลบ key จึงไม่ต้องมีเมธอดนี้ใน interface ของ API
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D4: at-least-once และ commit ล้มเหลว
- **ตัดสินใจ:** commit ล้มเหลวให้ log error แล้วทำงานต่อ
- **เหตุผลที่ agent เสนอ:** ถ้าข้อความถูกส่งซ้ำ การอัปเดตแบบมีเงื่อนไขทำให้ครั้งที่สองไม่เปลี่ยนอะไร
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D5: `/readyz` ของ API ไม่เช็ก Kafka
- **ตัดสินใจ:** ไม่เช็ก ใช้เหตุผลเดียวกับขั้น 3 / F1
- **เหตุผลที่ agent เสนอ:** นโยบายข้อ 4 ให้ POST ตอบ 201 ได้แม้ Kafka ล่ม API จึงยังทำงานได้
  ผลข้างเคียงคือ Kafka ล่มมีแค่ log ที่เตือน (อยู่ใน Known limitations)
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D6: Dockerfile, health และ shutdown ของ worker
- **ตัดสินใจ:**
  - Dockerfile เดียว มี final stage `worker` และ `api`
  - worker มี `/healthz` และ `/readyz` ที่ `:8081` (เจ้าของยืนยันว่าขั้น 5 ใช้ kind/Kubernetes)
  - graceful shutdown: ปล่อยให้ข้อความที่เริ่มแล้วทำจนจบ แล้วปิด reader, HTTP, Redis และ MongoDB ตามลำดับ
- **เหตุผลที่ agent เสนอ:** อิมเมจ distroless ใช้ exec probe ไม่ได้ และแต่ละอิมเมจควรมีแค่ไบนารีของตัวเอง
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D7: topic, partition, consumer group และ volume
- **ตัดสินใจ:**
  - topic `orders.created` มี 3 partition, replication 1
  - consumer group `orders-worker`
  - สร้าง topic ด้วย `kafka-init` และปิด auto-create
  - เก็บข้อมูล Kafka ใน named volume `kafka-data`
- **ย้อนยาก:** ลดจำนวน partition ไม่ได้
- **เหตุผลที่ agent เสนอ:**
  - ขั้น 5 scale worker ได้สูงสุด 3 ตัว
  - พิมพ์ชื่อ topic ผิดจะ error แทนการสร้าง topic ใหม่โดยไม่มีอะไรเตือน
  - event ที่ยังไม่ประมวลผลไม่หายเมื่อสั่ง `down`
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D8: healthcheck และหน่วยความจำของ Kafka
- **ตัดสินใจ:**
  - healthcheck ใช้ `kafka-broker-api-versions.sh` ทุก 15s
  - heap ของ broker `-Xmx512m -Xms512m`
  - `mem_limit` เริ่มที่ **1536m** (เจ้าของเลือก) แล้วปรับตามค่าที่วัดได้
- **เงื่อนไขเพิ่มของเจ้าของ:** ตรวจว่า healthcheck และ CLI สืบทอด `KAFKA_HEAP_OPTS` แล้วเปิด JVM ใหญ่เกิน heap ไหม
  - ผลตรวจ: สืบทอดจริง (`ps` เห็น `-Xms512m`) healthcheck จึงใช้ `env -u KAFKA_HEAP_OPTS`
  - หน่วยความจำที่เพิ่มขึ้นระหว่างที่ healthcheck รัน วัดได้ 100–120 MiB ทั้งแบบสืบทอดและแบบไม่สืบทอด
- **ผลวัดครั้งแรก:** peak 542 MiB (walkthrough-4 ข้อ 4.10)
- **ค่าหลังวัด (เจ้าของเลือก 2026-12-05 Asia/Bangkok):** `mem_limit: 1g` เท่ากับ mongo
- **ผลวัดซ้ำที่ 1g (เจ้าของวัดเอง 2026-12-05 Asia/Bangkok หลัง POST 1,000 ครั้ง):** kafka 420.3→523 MiB (`docker stats`), `memory.peak` 601 MiB, ทุกบริการ `OOMKilled=false Restarts=0`
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D9: `.gitattributes` สำหรับ `*.go`
- **ตัดสินใจ:** PR แยก (#5) ก่อนขั้น 4
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 4 / D10: สร้างไฟล์นี้
- **ตัดสินใจ:** สร้าง `docs/decisions.md` และย้อนบันทึก F1/D4 ของขั้น 3
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

---

## ขั้น 5 (เจ้าของอนุมัติแผน 2026-12-05 Asia/Bangkok)

ขั้นนี้มีแค่ข้อเท็จจริงและทางเลือก ไม่มี "เหตุผลที่ agent เสนอ" ตามที่เจ้าของสั่ง
ช่อง "เหตุผล (คำของเจ้าของ)" เว้นว่างไว้ให้เจ้าของเขียนเอง

### ขั้น 5 / D1: kind node เดียว ปัก node image ด้วย digest
- **ตัดสินใจ:**
  - kind v0.33.0 คลัสเตอร์ชื่อ `order-tracker` มี node เดียว (control-plane)
  - `kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5`
- **อยู่ในไฟล์:** `kind/cluster.yaml`
- **ข้อเท็จจริง:** release notes ของ kind v0.33.0 เขียนว่า "You *must* use the `@sha256` digest to guarantee an image built for this release"
  kubectl ของเครื่องเป็น v1.36.1 ซึ่งอยู่ในช่วงต่างกันได้ 1 minor ตามเอกสารของ kubectl
- **ทางเลือกที่ไม่ได้เลือก:** `v1.36.4` (ตรงกับ kubectl พอดี), minikube และ Kubernetes ในตัว Docker Desktop (CLAUDE.md ห้าม)
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D2: ทาง 5B บริการข้อมูลอยู่ใน compose ต่อเครือข่ายด้วย `docker network connect`
- **ตัดสินใจ:**
  - ในคลัสเตอร์มีแค่ `orders-api` และ `orders-worker`
  - node ต่อเข้า `order-tracker_default` ด้วย `docker network connect` (เจ้าของสั่งเอง)
  - Pod ใช้ `kafka:19092`, `mongo:27017`, `redis:6379`
- **ข้อเท็จจริง:** ทดสอบจาก Pod ทิ้งชั่วคราวแล้วว่า `kafka-topics.sh --describe` ที่ `kafka:19092` เห็น 3 partition
  ไม่ต้องแก้ listener ของ Kafka การเชื่อมหายเมื่อเครือข่ายของ compose ถูกสร้างใหม่
- **ทางเลือกที่ไม่ได้เลือก:** `host.docker.internal` + listener ใหม่ของ Kafka (ต้องแก้ `compose.yaml`), IP ของ gateway, ทาง 5A (บริการข้อมูลในคลัสเตอร์)
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D3: แท็กอิมเมจ `step5` + `IfNotPresent` โหลดด้วย `image-archive`
- **ตัดสินใจ:**
  - `order-tracker/orders-api:step5` และ `order-tracker/orders-worker:step5`
  - เขียน `imagePullPolicy: IfNotPresent` ให้เห็นชัด
  - โหลดด้วย `docker image save --platform linux/amd64` + `kind load image-archive`
  - ไม่ใช้ `:latest`
- **ข้อเท็จจริง:** Docker Desktop ของเจ้าของใช้ containerd image store ซึ่งทำให้ `kind load docker-image` ใช้ไม่ได้ (known issue ของ kind)
  Pod ที่ใช้ `:latest` ได้ `ImagePullBackOff` แม้อิมเมจอยู่ใน node แล้ว (เจ้าของทดสอบ)
- **ทางเลือกที่ไม่ได้เลือก:** `imagePullPolicy: Never`, local registry, ปิด containerd image store ของ Docker Desktop
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D4: Secret สร้างจากไฟล์ local ที่ gitignore
- **ตัดสินใจ:**
  - Secret `orders-secrets` (`MONGO_URI`, `REDIS_PASSWORD`) สร้างด้วย `kubectl create secret generic --from-env-file=k8s/secret.local.env`
  - ไฟล์ local อยู่ใน `.gitignore` และลบหลังสร้าง
  - ในรีโปมีแค่ `k8s/secret.example.env` (ค่า `CHANGE_ME`) ไม่มี Secret YAML
- **ข้อเท็จจริง:** Secret เป็น base64 ไม่ใช่การเข้ารหัส (เจ้าของถอดค่าของ Secret ตัวอย่างสมมติได้ทันที) รีโปเป็น public
- **ทางเลือกที่ไม่ได้เลือก:** `--from-literal` (ค่าเข้า history ของ PowerShell), Secret YAML ที่มี placeholder ใน `k8s/`
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D5: resources
- **ตัดสินใจ:**
  - requests `memory: 16Mi`, `cpu: 50m` ทั้งสองตัว
  - limits `memory` 35Mi (api) และ 33Mi (worker)
  - ไม่มี CPU limit
- **ข้อเท็จจริง:**
  - limit เท่ากับ `mem_limit` ใน compose (4 × ค่าที่วัด) ยังไม่ได้วัดใน kind เพราะไม่มี metrics-server
  - requests เลือกเอง ไม่ได้วัด
  - เอกสาร Kubernetes: "`cpu` limits are enforced by CPU throttling"
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D6: liveness ที่ `/healthz` และ readiness ที่ `/readyz`
- **ตัดสินใจ:**
  - liveness: `/healthz` (ไม่แตะ dependency) period 10, timeout 2, failure 3
  - readiness: `/readyz` (ping MongoDB) period 5, timeout 4, failure 3
  - ไม่มี initialDelay และไม่มี startupProbe ทั้ง api (:8080) และ worker (:8081)
- **ข้อเท็จจริง (เจ้าของทดสอบ):**
  - หยุด MongoDB แล้ว Pod เป็น `READY 0/1` และ `RESTARTS 0` endpoint เป็น `ready=False`
  - แพตช์ liveness path เป็น `/nope` ได้ `RESTARTS=2` ภายใน 75 วินาที
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D7: ไม่ใส่ `HTTP_ADDR`/`WORKER_HTTP_ADDR` ใน ConfigMap
- **ตัดสินใจ:** ใช้ค่าตั้งต้น `:8080` และ `:8081` (`internal/config/config.go` บรรทัด 45 และ 54)
- **ข้อเท็จจริง:** `go doc net.Listen`: ถ้า host ว่าง "Listen listens on all available unicast and anycast IP addresses of the local system"
  probe และ Service ต่อมาที่ IP ของ Pod ถ้าฟังที่ `127.0.0.1` จะล้ม แต่ `port-forward` ยังใช้ได้
- **ทางเลือกที่ไม่ได้เลือก:** ใส่ `HTTP_ADDR: ":8080"` ใน ConfigMap ให้เห็นชัด
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D8: `terminationGracePeriodSeconds: 30`
- **ตัดสินใจ:** 30 วินาทีทั้งสองตัว (เท่าค่าตั้งต้น เขียนให้เห็นชัด) และไม่ใช้ preStop
- **ข้อเท็จจริง:**
  - `SHUTDOWN_TIMEOUT` คือ 10s และ `consumer.Close()` ของ worker ไม่มี timeout ของเรา
  - เจ้าของวัดเวลาลบ Pod ของ worker ได้ 8.2, 3.9 และ 3.9 วินาที (รวมเวลาของ `kubectl`)
  - ยังไม่ได้แยกเวลาเป็นส่วนๆ
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D9: namespace `order-tracker`
- **ตัดสินใจ:** ทุก object อยู่ใน namespace `order-tracker` (`k8s/namespace.yaml`)
- **ทางเลือกที่ไม่ได้เลือก:** namespace `default`
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_

### ขั้น 5 / D10: `.gitattributes` บังคับ LF สำหรับ `*.yaml`, `*.yml`, `*.env`
- **ตัดสินใจ:** ต่อท้ายของเดิม 3 บรรทัด (`text eol=lf`)
- **ข้อเท็จจริง:** ตอน `git add kind/cluster.yaml` git เตือนว่าจะเปลี่ยน LF เป็น CRLF ในสำเนาบนเครื่อง
  เอกสารของ kind และ `kubectl --from-env-file` ไม่ได้บอกว่าตัด `\r` ทิ้งหรือไม่
- **เหตุผล (คำของเจ้าของ):**

  > _(เจ้าของเขียน)_
