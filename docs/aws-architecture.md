# Order Tracker บน AWS (ร่างแนวคิด ขั้น 6)

> **สถานะของเอกสารนี้**
> - ร่างโดย Claude Code รอเจ้าของตรวจ
> - เป็นแผนภาพแนวคิดเท่านั้น **ยังไม่ได้ deploy** และไม่ได้เรียกใช้บัญชี AWS ใดๆ
> - **ไม่ได้ยืนยันว่าทีมที่ Bitkub ใช้ AWS** เอกสารนี้ใช้ AWS เป็นตัวอย่างเพื่อฝึกคิดเรื่องการวางระบบ
> - ข้อความในเอกสารอิงข้อเท็จจริงจากลิงก์ในหัวข้อ "แหล่งอ้างอิง" เท่านั้น สิ่งที่ยังไม่ได้ตรวจแยกไว้ในหัวข้อ "ยังไม่ได้ตรวจ"

## เทียบกับระบบที่รันบนเครื่อง

| บนเครื่อง (ขั้น 2–5) | บน AWS (แนวคิด) |
|---|---|
| kind (Kubernetes node เดียว) | Amazon EKS |
| MongoDB ใน compose | Amazon DocumentDB |
| Redis ใน compose | Amazon ElastiCache |
| Kafka ใน compose | Amazon MSK |
| image ที่ build บนเครื่องแล้วโหลดเข้า kind | Amazon ECR |

## 1) แผนภาพ

```mermaid
flowchart TB
    client["Client บนอินเทอร์เน็ต"]
    entry["ทางเข้า (ยังไม่ได้ตรวจบริการ)"]
    ecr["Amazon ECR<br/>เก็บ image ของ orders-api และ orders-worker"]
    noderole["IAM role ของ EKS node"]
    controlplane["EKS control plane<br/>AWS ดูแล กระจาย 3 AZ"]

    subgraph region["AWS Region"]
        subgraph vpc["VPC"]
            igw["Internet gateway"]
            nodesg["Security group ของ EKS node"]
            datasg["Security group ของบริการข้อมูล (ที่เสนอ ยังไม่ได้ตรวจ)<br/>อนุญาตเฉพาะทราฟฟิกจาก SG ของ EKS node"]

            subgraph aza["Availability Zone a"]
                subgraph puba["Public subnet a"]
                    nata["NAT gateway a"]
                end
                subgraph priva["Private subnet a"]
                    nodea["EKS worker node a<br/>Pod: orders-api, orders-worker"]
                    docdba["Amazon DocumentDB"]
                    cachea["Amazon ElastiCache"]
                    mska["Amazon MSK"]
                end
            end

            subgraph azb["Availability Zone b"]
                subgraph pubb["Public subnet b"]
                    natb["NAT gateway b"]
                end
                subgraph privb["Private subnet b"]
                    nodeb["EKS worker node b<br/>Pod: orders-api, orders-worker"]
                    docdbb["Amazon DocumentDB"]
                    cacheb["Amazon ElastiCache"]
                    mskb["Amazon MSK"]
                end
            end
        end
    end

    client --> entry
    entry --> nodea
    entry --> nodeb

    nodea --> docdba
    nodea --> cachea
    nodea --> mska
    nodeb --> docdbb
    nodeb --> cacheb
    nodeb --> mskb

    nodea -.->|ขาออกทางเดียว| nata
    nodeb -.->|ขาออกทางเดียว| natb
    nata --> igw
    natb --> igw

    nodea -.->|pull image| ecr
    nodeb -.->|pull image| ecr
    nodea -.->|ใช้ role| noderole
    nodeb -.->|ใช้ role| noderole
    controlplane -.->|จัดการ| nodea
    controlplane -.->|จัดการ| nodeb

    nodesg -.->|คุม| nodea
    nodesg -.->|คุม| nodeb
    datasg -.->|คุม| docdba
    datasg -.->|คุม| cachea
    datasg -.->|คุม| mska
    datasg -.->|คุม| docdbb
    datasg -.->|คุม| cacheb
    datasg -.->|คุม| mskb
```

วิธีอ่านแผนภาพ:
- เส้นทึบ คือทราฟฟิกของแอป (client เรียก API, Pod เรียกบริการข้อมูล, NAT ส่งออกไป internet gateway)
- เส้นประ คือความสัมพันธ์ด้านการจัดการหรือการคุมสิทธิ์ (pull image, ใช้ IAM role, security group คุมกล่องไหน)
- กล่อง "ทางเข้า" วาดไว้นอก subnet โดยตั้งใจ เพราะยังไม่ได้ตรวจว่าจะใช้บริการอะไร และต้องอยู่ subnet ไหน
- เส้นประจาก node ไป ECR ไม่ได้บอกเส้นทางเครือข่ายจริง (ดูหัวข้อ "ยังไม่ได้ตรวจ")
- DocumentDB, ElastiCache และ MSK วาดไว้ทั้งสอง AZ เพื่อแสดงแนวคิดการใช้หลาย AZ เท่านั้น ยังไม่ได้ตรวจว่าแต่ละบริการกระจายข้าม AZ อย่างไร

## 2) ตารางกล่องในแผนภาพ

| กล่อง | อยู่ subnet ไหน | เหตุผล 1 ประโยค |
|---|---|---|
| Internet gateway | ไม่อยู่ใน subnet (ผูกกับ VPC) | subnet ที่ route table มีเส้นทางไป internet gateway คือ public subnet ดังนั้นต้องมี internet gateway ก่อนจึงจะมี public subnet ได้ |
| NAT gateway a / b | Public subnet ของแต่ละ AZ | NAT gateway ให้ private subnet ออกอินเทอร์เน็ตได้ทางเดียว และเอกสารแนะนำให้มี NAT gateway ต่อ AZ ที่ใช้งาน |
| EKS worker node a / b (orders-api, orders-worker) | Private subnet ของแต่ละ AZ | เซิร์ฟเวอร์ที่ไม่ต้องให้เข้าจากอินเทอร์เน็ตโดยตรงไม่ควรอยู่ public subnet และการกระจายหลาย AZ ช่วยกันล่มทีละ AZ |
| Amazon DocumentDB | Private subnet | เป็นฐานข้อมูลหลักที่มีแค่ Pod ของเราเรียก จึงไม่ต้องให้เข้าจากอินเทอร์เน็ต |
| Amazon ElastiCache | Private subnet | เป็น cache ที่มีแค่ orders-api (อ่าน/เขียน cache) และ orders-worker (ลบ key หลังอัปเดต) เรียก จึงไม่ต้องให้เข้าจากอินเทอร์เน็ต |
| Amazon MSK | Private subnet | เป็น Kafka ที่มีแค่ orders-api (ส่ง event) และ orders-worker (รับ event) เรียก จึงไม่ต้องให้เข้าจากอินเทอร์เน็ต |
| Security group ของ EKS node | ผูกกับ node (ไม่ใช่ subnet) | security group เป็น firewall ที่คุมทราฟฟิกเข้า/ออกของ EC2 instance ซึ่ง worker node เป็น instance แบบนั้น |
| Security group ของบริการข้อมูล | ยังไม่ระบุ (ดู "ยังไม่ได้ตรวจ") | เป็นการออกแบบที่เสนอ (ให้เฉพาะ node เข้าถึงข้อมูลได้ ตามหลักให้สิทธิ์น้อยที่สุด) ยังไม่ได้ตรวจเอกสารว่า DocumentDB, ElastiCache และ MSK ใช้ security group แบบนี้ได้อย่างไร |
| IAM role ของ EKS node | ไม่อยู่ใน subnet (เป็นบริการ IAM) | node ใน node group ต้องใช้ EKS node IAM role และ role ให้ credential ชั่วคราวแทนการฝัง access key |
| Amazon ECR | ไม่อยู่ใน VPC ของเรา | ECR เป็นที่เก็บ container image ที่ EKS pull ไปใช้ได้ แทนการโหลด image เข้า kind เองแบบบนเครื่อง |
| EKS control plane | ไม่อยู่ใน VPC ของเรา | AWS ดูแล Kubernetes control plane และกระจายไว้ 3 AZ ส่วนเราดูแลการอัปเดต worker node (ยกเว้นใช้ Auto Mode) |
| ทางเข้า (ยังไม่ได้ตรวจบริการ) | ยังไม่ระบุ | ยังไม่ได้ตรวจเอกสารบริการที่ใช้รับทราฟฟิกจากอินเทอร์เน็ต จึงไม่ระบุชื่อบริการและ subnet |

## 3) ต้องตรวจก่อนย้ายของจริง

1. **ElastiCache Serverless ต้องใช้ TLS**
   ElastiCache Serverless ใช้ได้กับ client ที่รองรับ TLS เท่านั้น
   ตอนนี้ orders-api และ orders-worker ต่อ Redis ใน compose แบบไม่เปิด TLS (`internal/rediscache/cache.go` ใช้ไลบรารี `github.com/redis/go-redis/v9` ใน `go.mod`)
   ถ้าเลือก Serverless ต้องเพิ่มการตั้งค่า TLS ในการต่อ Redis ของแอป และต้องตรวจเอกสารของ go-redis ว่าเปิด TLS อย่างไร

2. **DocumentDB ไม่รองรับทุก API ของ MongoDB**
   DocumentDB เลียนแบบ API ของ MongoDB หลายเวอร์ชัน แต่ไม่รองรับทุก API
   ต้องเทียบฟีเจอร์ที่แอปใช้กับตารางความเข้ากันได้ในเอกสาร อย่างน้อย:
   - การอัปเดตแบบมีเงื่อนไขของ worker: `MarkProcessed` ใน `internal/mongorepo/repo.go` ใช้ `UpdateOne`
     กับ filter `_id` + `status: pending` และ `$set` ในคำสั่งเดียว แล้วอ่าน `ModifiedCount`
     ต้องตรวจว่า DocumentDB รองรับ operator และการ write เอกสารเดียวแบบ atomic เหมือนที่โค้ดคาดไว้
   - คำสั่งอื่นที่ orders-api ใช้ (insert, find ด้วย `_id`, ping สำหรับ `/readyz`)
   - ไดรเวอร์: แอปใช้ `go.mongodb.org/mongo-driver/v2` (v2.10.1 ใน `go.mod`)
     เอกสาร DocumentDB บอกว่าไดรเวอร์ต้องเข้ากันได้กับ MongoDB 5.0 ขึ้นไป ต้องตรวจว่าไดรเวอร์ Go v2 เวอร์ชันนี้เข้าเงื่อนไข
   - เวอร์ชัน MongoDB ที่รองรับ: เอกสาร DocumentDB สองหน้าบอกไม่ตรงกัน
     หน้า compatibility ระบุ 3.6, 4.0, 5.0 และ 8.0 ส่วน FAQ ระบุรวม 6.0 และ 7.0 ด้วย
     ต้องดูเวอร์ชันที่ใช้งานได้จริงใน console หรือเอกสารล่าสุดก่อนเลือก

3. **การต่อ Kafka ของแอปกับ MSK**
   แอปใช้ `github.com/segmentio/kafka-go` ต่อ Kafka ใน compose แบบไม่มี auth และไม่มี TLS
   ยังไม่ได้ตรวจว่า MSK (Provisioned หรือ Serverless) บังคับ auth หรือ TLS แบบไหน และ kafka-go รองรับแบบนั้นหรือไม่

## 4) ยังไม่ได้ตรวจ

รายการนี้ตั้งใจไม่เดา ต้องตรวจเอกสารทางการก่อนเขียนเพิ่ม

- **ราคา** ของทุกบริการในแผนภาพ (EKS, node, NAT gateway, DocumentDB, ElastiCache, MSK, ECR) ไม่ใส่ตัวเลขใดๆ
- **บริการเก็บ secret ของ AWS** ที่จะใช้แทน Kubernetes Secret ที่ทำในขั้น 5 (รหัสผ่าน DocumentDB และ ElastiCache)
- **วิธีให้ Pod ได้ IAM role** ของตัวเอง (แยกจาก role ของ node) เพื่อให้สิทธิ์น้อยที่สุดระดับ Pod
- **security group ของบริการข้อมูล** (DocumentDB, ElastiCache, MSK) ผูกแบบเดียวกับ EC2 instance หรือไม่ และตั้งค่าที่ไหน
- **พอร์ตของแต่ละบริการ** (DocumentDB, ElastiCache, MSK) ที่ต้องเปิดใน security group
- **บริการใดมีในรีเจียนไทย** (ap-southeast-7) ข้อที่ตรวจแล้วมีแค่ว่ารีเจียนนี้มี 3 AZ และต้องเปิดใช้งานเองก่อน
- **บริการทางเข้า** จากอินเทอร์เน็ตมายัง orders-api และต้องวางใน subnet ไหน
- **เส้นทางเครือข่ายที่ node ใช้ pull image จาก ECR** (ผ่าน NAT gateway หรือทางอื่น)
- **วิธีกระจาย DocumentDB, ElastiCache และ MSK ข้าม AZ** (จำนวน instance หรือ broker ต่อ AZ และใครเป็นตัวหลัก)
- **เลือก Provisioned หรือ Serverless** ของ MSK และ ElastiCache และเลือก engine ของ ElastiCache (Valkey, Memcached หรือ Redis OSS)
- **ประเภท node** (node group ที่เราดูแลเอง หรือ EKS Auto Mode) และขนาด instance

## 5) แหล่งอ้างอิง

ตรวจเมื่อ 6 ธ.ค. 2569 (ลิงก์ทั้งหมดเป็นเอกสารทางการของ AWS)

| หัวข้อ | ลิงก์ |
|---|---|
| public/private subnet และ internet gateway | https://docs.aws.amazon.com/vpc/latest/userguide/VPC_Internet_Gateway.html |
| NAT gateway ต่อ AZ, หลาย AZ, เซิร์ฟเวอร์ไม่ควรอยู่ public subnet | https://docs.aws.amazon.com/vpc/latest/userguide/create-vpc-options.html |
| EKS control plane ที่ AWS ดูแล | https://docs.aws.amazon.com/eks/latest/userguide/what-is-eks.html |
| การอัปเดต worker node เป็นหน้าที่เรา (ยกเว้น Auto Mode) | https://docs.aws.amazon.com/eks/latest/best-practices/cluster-upgrades.html |
| EKS node IAM role | https://docs.aws.amazon.com/eks/latest/userguide/worker.html |
| IAM best practices | https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html |
| Security group | https://docs.aws.amazon.com/vpc/latest/userguide/vpc-security-groups.html |
| DocumentDB ความเข้ากันได้กับ MongoDB, ไดรเวอร์ต้องเข้ากับ MongoDB 5.0 ขึ้นไป | https://docs.aws.amazon.com/documentdb/latest/devguide/compatibility.html |
| DocumentDB FAQ (รองรับ API ของ MongoDB ส่วนใหญ่แต่ไม่ครบทุกตัว) | https://aws.amazon.com/documentdb/faqs/ |
| ElastiCache engine และ Serverless กับ TLS | https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/WhatIs.corecomponents.html |
| MSK Provisioned และ Serverless | https://docs.aws.amazon.com/msk/latest/developerguide/what-is-msk.html |
| ECR ใช้กับ EC2, Fargate, EKS | https://docs.aws.amazon.com/AmazonECR/latest/userguide/ecr-use-cases.html |
| รีเจียน ap-southeast-7 (3 AZ, ต้องเปิดใช้งานเอง) | https://docs.aws.amazon.com/global-infrastructure/latest/regions/aws-regions.html |
