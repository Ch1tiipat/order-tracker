# เฉลยขั้นที่ 4: "อ่านโค้ดแล้วตอบ"

> เปิดไฟล์นี้หลังจากเขียนคำตอบของคุณเองใน `docs/answers/step-4.md` แล้ว
> คำถามอยู่ที่ `docs/walkthrough-4.md` หัวข้อ 5

ตัวเลขที่อ้างถึงมาจากการรันของผมเมื่อ 2026-12-04/05 Asia/Bangkok (ดู "ผลที่ควรเห็น" ใน `docs/answers/step-4.md`)
ข้อที่เขียนว่า **ยังไม่ได้รัน** คือคำตอบที่ได้จากการอ่านโค้ด ผมไม่ได้ทดสอบจริง

---

1. **Kafka ปิด**
   - POST ใช้เวลาประมาณ 2 วินาที และได้ `201` ทุกครั้ง
     (Claude Code วัดได้ `2.009s`, `2.011s`, `2.003s` ส่วนเจ้าของวัดได้ `2.075s` เมื่อ 2026-12-05 Asia/Bangkok)
   - เวลานี้มาจาก `KAFKA_TIMEOUT` ค่าตั้งต้น `2*time.Second` ใน `config.go` (`parsePositiveDuration("KAFKA_TIMEOUT", …)`)
     `PublishOrderCreated` ใน `publisher.go` นำค่านี้ไปใช้ใน `context.WithTimeout(ctx, p.timeout)` ก่อนเรียก `WriteMessages`
     handler รอจน publish จบแล้วค่อยตอบ 201 เวลาของ POST จึงเท่ากับเวลารอนี้
   - หลังเปิด Kafka: ในการทดสอบของเจ้าของ order ยังเป็น `pending` ตามนโยบายข้อ 4
     และ `LOG-END-OFFSET` ไม่เปลี่ยน แปลว่าข้อความไม่ถูกเขียนลง Kafka
     ไม่มีโค้ดของเราส่งซ้ำ แต่ข้อความอาจถูกส่งทีหลังหรือไม่ก็ได้ (ดูข้อ 4)
   - กรณี `curl.exe --max-time 1` (**ยังไม่ได้รัน**):
     - client ยกเลิกเองหลัง 1 วินาที ได้ error `curl: (28) Operation timed out` และไม่ได้ response
     - `repo.Create` ทำเสร็จไปก่อนแล้ว (ใช้เวลาไม่กี่ ms) order จึงอยู่ใน MongoDB เป็น `pending`
     - `publishOrderCreated` ใช้ `context.WithoutCancel(requestCtx)` การตัดการเชื่อมต่อของ client จึงไม่ยกเลิกการส่ง
       server ยังรอครบ 2 วินาที แล้ว log `publish orders.created failed…` จากนั้นเขียน 201 ไปที่ connection ที่ปิดแล้ว
     - client ไม่รู้ id ของ order ที่ถูกสร้าง ถ้าลองใหม่จะได้ order ซ้ำ (ไม่มี idempotency key ฝั่ง client)

2. **event ซ้ำ**
   - ใน 4.5 `updatedAt` **ไม่เปลี่ยน**
   - เพราะ filter ของ `MarkProcessed` มี `{Key: "status", Value: order.StatusPending}`
     order ที่เป็น `processed` แล้วไม่ match จึงไม่มีการ `$set` ใดๆ (`ModifiedCount = 0`)
     `Handle` ได้ `changed = false` แล้วเรียก `whyNotChanged` ซึ่ง `Exists` ได้ true ผลจึงเป็น `AlreadyProcessed`
     log: `"msg":"order not changed"` พร้อม `"outcome":"already processed"`
   - ถ้าลบเงื่อนไข `status` ออกจาก filter (**ยังไม่ได้รัน**):
     - filter เหลือแค่ `_id` จึง match order เดิมทุกครั้ง และ `$set` เขียน `updatedAt` เป็น `p.now()` ของรอบนี้ซึ่งต่างจากค่าเดิม
       ทำให้ `ModifiedCount = 1` และ `MarkProcessed` คืน true
     - `updatedAt` **เปลี่ยน** เป็นเวลาที่ worker อ่าน event ซ้ำ
     - `Handle` ได้ `outcome = Processed` และ log `"msg":"order processed"` ซึ่ง**ไม่มี field `outcome`**
       (`Handle` ใส่ `outcome` เฉพาะใน log `order not changed`)
       คำสั่ง `Select-String "outcome"` ใน 4.5 จึงไม่เจอบรรทัดใดเลย
     - ผลเสียอื่น: order ที่สถานะไม่ใช่ `pending` (ถ้าวันหลังมีสถานะอื่น) จะถูกเปลี่ยนกลับเป็น `processed`

3. **commit offset**
   - `Run` ใน `loop.go` เรียก `l.commit(ctx, msg)` หลังจาก `handleUntilFinished` คืน true เท่านั้น
     `handleUntilFinished` คืน true เมื่อ `outcome.ShouldCommit()` เป็นจริง คือทุก outcome ยกเว้น `Retry`
     (`Processed`, `AlreadyProcessed`, `NotFound`, `NotPending`, `Skipped`)
     ถ้าได้ `Retry` loop ลองข้อความเดิมซ้ำ และถ้าได้สัญญาณปิดระหว่างนั้นจะออกโดยไม่ commit
   - ไม่ใช้ `ReadMessage` เพราะเมื่อมี `GroupID` kafka-go จะ commit ให้ทันทีที่อ่าน ซึ่งเกิด**ก่อน**ประมวลผล
     (คอมเมนต์ใน `consumer.go` เหนือ `FetchMessage`)
     ถ้า worker ดับหลังอ่านแต่ก่อน `MarkProcessed` Kafka ถือว่าข้อความนั้นทำแล้ว event จึงหายและ order ค้าง `pending`
     `FetchMessage` ไม่ commit ส่วน `CommitMessage` เรียกเองหลังทำเสร็จ
   - ถ้าข้ามข้อความที่ได้ `Retry` (offset N) ไปทำข้อความถัดไป (N+1) แล้ว commit สำเร็จ (**ยังไม่ได้รัน**):
     - Kafka เก็บตำแหน่งที่ commit ไว้ 1 ค่าต่อ partition ต่อ group การ commit N+1 จึงนับว่า N ทำเสร็จแล้วด้วย
     - หลัง restart group เริ่มอ่านต่อจากหลัง N+1 ข้อความ N ไม่ถูกส่งมาอีก
     - order ของข้อความ N ค้าง `pending` ตลอดไป ไม่มี error ให้เห็น นอกจาก log warn ตอนที่ล้มเหลว
       (คอมเมนต์เหนือ `handleUntilFinished` อธิบายเหตุผลนี้ไว้)

4. **log "publish failed"**
   - log นี้บอกแค่ว่า**การรอผล**หมดเวลา ข้อความอาจถูกส่งทีหลังหรือไม่ก็ได้
     ในการทดสอบของเจ้าของ (2026-12-05 Asia/Bangkok) ข้อความไม่ถูกเขียนลง Kafka (`LOG-END-OFFSET` 373/296/340 ไม่เปลี่ยน)
   - `PublishOrderCreated` ครอบ `WriteMessages` ด้วย `context.WithTimeout(ctx, p.timeout)`
     คอมเมนต์เหนือ `PublishOrderCreated` เขียนว่าข้อความ "may or may not have been written"
   - กลไกที่โค้ดของ kafka-go v0.4.51 `writer.go` ยืนยันได้:
     - `WriteMessages` คืน `ctx.Err()` ทันทีเมื่อ ctx หมดเวลา (บรรทัด 675–676) โดยไม่ยกเลิก batch
     - ข้อความที่เข้า batch แล้ว (บรรทัด 1045–1054) ถูกส่งโดย goroutine เบื้องหลัง
       ซึ่งใช้ `context.Background()` กับ `WriteTimeout` (บรรทัด 730) และลองซ้ำได้สูงสุด 10 ครั้งเป็นค่าตั้งต้น (บรรทัด 794, 1110–1165)
       จึงอาจเขียนลง Kafka ได้หลังจาก log error ถ้า Kafka กลับมาก่อนการลองซ้ำหมด
     - ถ้าหมดเวลาก่อนเข้า batch (ขอข้อมูล partition ด้วย ctx ของผู้เรียก บรรทัด 651)
       หรือลองซ้ำครบแล้วยังล้ม หรือได้ error ที่ไม่ใช่ชั่วคราว (บรรทัด 1162–1164) ข้อความไม่ถูกส่ง
     - เอกสารบรรทัด 601–608: "they might also still be written after this method has already returned"
   - การรันของ Claude Code เคยเห็น 1 ใน 4 order ที่ log ว่า failed กลายเป็น `processed` ทีหลัง
     **ยังไม่ได้ยืนยันกลไก** และยังไม่รู้ว่าแต่ละการทดสอบเข้ากรณีไหนข้างบน
   - ถ้าส่ง event ซ้ำด้วยมือให้ order ที่ถูกส่งไปแล้วและเป็น `processed` แล้ว:
     `MarkProcessed` ไม่ match จึงได้ false แล้ว `Exists` ได้ true
     log `"msg":"order not changed"` และ `"outcome":"already processed"` จากนั้นลบ key แล้ว commit
     ข้อมูลไม่เสียหาย `updatedAt` ไม่เปลี่ยน (เหตุผลเดียวกับข้อ 2)
   - การตรวจก่อนแก้ด้วยมือจึงสำคัญกับการแก้ MongoDB ตรงๆ (เช่น ตั้ง `status` เอง) มากกว่าการส่ง event ซ้ำ ซึ่งปลอดภัยอยู่แล้ว

5. **stale cache**
   - **ไม่ได้ทั้งหมด** การ `Delete` ใน `invalidate` ทำให้ปัญหาลดลง แต่ยังมีช่องว่าง 2 แบบ
   - **แบบที่ 1: race ระหว่าง `getOrder` กับ worker** (**ยังไม่ได้รัน** เพราะต้องจังหวะเวลาตรงกันพอดี)
     1. GET: `a.cache.Get` ไม่เจอ key จึงได้ `cacheMiss`
     2. GET: `a.repo.Get` อ่านได้ `pending`
     3. worker: `MarkProcessed` เปลี่ยนเป็น `processed`
     4. worker: `invalidate` ลบ key ซึ่งยังไม่มีอยู่ จึงไม่ได้ลบอะไร
     5. GET: `cacheStatus == cacheMiss` จึงเรียก `Set` เขียน `pending` ลง Redis
     6. GET ถัดๆ ไปได้ `HIT` + `pending` ทั้งที่ MongoDB เป็น `processed` แล้ว
   - **แบบที่ 2: ลบไม่สำเร็จ** ถ้า Redis ล่มหรือ timeout ตอน `Delete` `invalidate` แค่ log warn
     `cache delete failed, old value may stay until CACHE_TTL` แล้ว commit ต่อ ไม่ลองลบซ้ำ (D3)
   - ค่าเก่าค้างได้นานสูงสุด `CACHE_TTL` นับจากตอน `Set` ค่าตั้งต้นคือ `30*time.Second` ใน `config.go`
     (`parsePositiveDuration("CACHE_TTL", …)`) และ `compose.yaml` ไม่ได้ตั้งค่านี้
