module github.com/infantilo/openmediaplatform/orchestrator

go 1.26.11

require (
	github.com/expr-lang/expr v1.18.2
	github.com/go-asn1-ber/asn1-ber v1.5.8
	github.com/go-ldap/ldap/v3 v3.4.15
	github.com/hashicorp/raft v1.8.0
	github.com/hashicorp/raft-boltdb/v2 v2.4.2
	github.com/jackc/pgx/v5 v5.13.0
	github.com/minio/minio-go/v7 v7.4.1
	github.com/nats-io/nats.go v1.56.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	golang.org/x/crypto v0.61.0
	golang.org/x/net v0.64.0
)

require (
	github.com/Azure/go-ntlmssp v0.1.1 // indirect
	github.com/boltdb/bolt v1.3.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/fatih/color v1.19.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/hashicorp/go-hclog v1.6.3 // indirect
	github.com/hashicorp/go-immutable-radix v1.3.1 // indirect
	github.com/hashicorp/go-metrics v0.7.0 // indirect
	github.com/hashicorp/go-msgpack/v2 v2.1.5 // indirect
	github.com/hashicorp/golang-lru v1.0.2 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/klauspost/cpuid/v2 v2.4.0 // indirect
	github.com/klauspost/crc32 v1.3.0 // indirect
	github.com/mattn/go-colorable v0.1.15 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/minio/crc64nvme v1.1.1 // indirect
	github.com/minio/md5-simd v1.1.2 // indirect
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/rs/xid v1.6.0 // indirect
	github.com/tinylib/msgp v1.6.4 // indirect
	github.com/zeebo/xxh3 v1.1.0 // indirect
	go.etcd.io/bbolt v1.4.1 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	gopkg.in/ini.v1 v1.67.3 // indirect
)

require (
	github.com/infantilo/openmediaplatform/jobwire v0.0.0
	github.com/infantilo/openmediaplatform/nodeoptions v0.0.0
	github.com/infantilo/open-media-platform/functiondirectory v0.0.0
	github.com/infantilo/openmediaplatform/podmanrun v0.0.0
	github.com/infantilo/openmediaplatform/tools/contract-check v0.0.0-00010101000000-000000000000
	github.com/infantilo/openmediaplatform/update v0.0.0
	github.com/klauspost/compress v1.20.2 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	golang.org/x/sys v0.51.0
)

replace github.com/infantilo/openmediaplatform/tools/contract-check => ../tools/contract-check

replace github.com/infantilo/openmediaplatform/nodeoptions => ../nodeoptions

replace github.com/infantilo/openmediaplatform/jobwire => ../jobwire

replace github.com/infantilo/open-media-platform/functiondirectory => ../functiondirectory

replace github.com/infantilo/openmediaplatform/podmanrun => ../podmanrun

replace github.com/infantilo/openmediaplatform/update => ../update
