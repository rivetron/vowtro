# Local checks. Everything runs against throwaway containers on localhost.
DB = postgres://postgres:test@127.0.0.1:55432/postgres
BQ = http://127.0.0.1:59050
# Databases that every run tries for real. Any other kind joins in when its address is set, such as VOWTRO_TEST_REDIS.
SOURCES = VOWTRO_TEST_POSTGRES=$(DB:/postgres=/sources) VOWTRO_TEST_MYSQL=mysql://root:test@127.0.0.1:53306/test VOWTRO_TEST_MARIADB=mariadb://root:test@127.0.0.1:53307/test \
	VOWTRO_TEST_MONGODB="mongodb://root:test@127.0.0.1:57017/test?authSource=admin&directConnection=true"

.PHONY: test services services-down check ui e2e

services:
	@docker inspect vowtro-test-db >/dev/null 2>&1 || docker run -d --name vowtro-test-db -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 --tmpfs /var/lib/postgresql postgres:18-alpine -c fsync=off -c max_connections=300
	@docker inspect vowtro-test-bq >/dev/null 2>&1 || docker run -d --name vowtro-test-bq -p 127.0.0.1:59050:9050 ghcr.io/goccy/bigquery-emulator:latest --project=test --dataset=usage
	@docker inspect vowtro-test-mysql >/dev/null 2>&1 || docker run -d --name vowtro-test-mysql -e MYSQL_ROOT_PASSWORD=test -e MYSQL_DATABASE=test -p 127.0.0.1:53306:3306 mysql:8.4
	@docker inspect vowtro-test-mariadb >/dev/null 2>&1 || docker run -d --name vowtro-test-mariadb -e MARIADB_ROOT_PASSWORD=test -e MARIADB_DATABASE=test -p 127.0.0.1:53307:3306 mariadb:11.4
	@docker inspect vowtro-test-mongo >/dev/null 2>&1 || docker run -d --name vowtro-test-mongo -e MONGO_INITDB_ROOT_USERNAME=root -e MONGO_INITDB_ROOT_PASSWORD=test -p 127.0.0.1:57017:27017 mongo:8.0
	@docker start vowtro-test-db vowtro-test-bq vowtro-test-mysql vowtro-test-mariadb vowtro-test-mongo >/dev/null
	@until docker exec vowtro-test-db pg_isready -q; do sleep 0.2; done
	@docker exec vowtro-test-db createdb -U postgres sources 2>/dev/null || true
	@until docker exec vowtro-test-mysql mysql -h127.0.0.1 -uroot -ptest -e "select 1" >/dev/null 2>&1; do sleep 0.5; done
	@until docker exec vowtro-test-mariadb mariadb -h127.0.0.1 -uroot -ptest -e "select 1" >/dev/null 2>&1; do sleep 0.5; done
	@# On its first start, Mongo sometimes finds its own port still taken and stops.
	@until docker start vowtro-test-mongo >/dev/null && docker exec vowtro-test-mongo mongosh --quiet -u root -p test --eval "db.hello().ok" >/dev/null 2>&1; do sleep 0.5; done

services-down:
	docker rm -f vowtro-test-db vowtro-test-bq vowtro-test-mysql vowtro-test-mariadb vowtro-test-mongo

# Both editions: the commercial one, which holds everything, and then what differs in the community one.
TEST = VOWTRO_TEST_DATABASE_URL=$(DB) VOWTRO_TEST_BIGQUERY_URL=$(BQ) $(SOURCES) go test -race -parallel 6
test: services
	go vet ./... && go vet -tags ee ./...
	$(TEST) -tags ee ./...
	$(TEST) ./internal/api ./internal/core ./internal/web ./cmd/...

# Its own copy of the demo, so a test run never resets the one you are looking at.
DEMO = DEMO_PORT=18090 DEMO_COMPANY_PORT=18091 DEMO_MAIL_PORT=18092 DEMO_BIGQUERY_PORT=18093 DEMO_STORES=181 \
	DEMO_RECHECK_DELAYS=6s,12s DEMO_DELETE_DELAY=5s DEMO_REMINDER_AFTER=1h docker compose -p vowtro-e2e -f ../deploy/demo.yaml

ui:
	cd ui && npm run check

# A fresh demo stack with short rechecks, then the browser tests against it.
e2e:
	$(DEMO) down -v --remove-orphans
	$(DEMO) up -d --build --wait
	until $(DEMO) logs company 2>&1 | grep -q ready; do sleep 0.3; done
	cd ui && VOWTRO_URL=http://localhost:18090 COMPANY_URL=http://localhost:18091 MAIL_URL=http://localhost:18092 \
		npx playwright test --reporter=line
	$(DEMO) down -v

check:
	$(MAKE) -j2 test ui
	$(MAKE) e2e
