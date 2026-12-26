COMPOSE_TEST = docker compose -p campaign-test -f docker-compose.test.yml

.PHONY: test

# Test başarısız olursa container'lar incelenebilsin diye kalır; ilk satır sonraki çalıştırmada temizler.
test:
	$(COMPOSE_TEST) down -v
	$(COMPOSE_TEST) build
	$(COMPOSE_TEST) run --rm web-test
	$(COMPOSE_TEST) run --rm test
	$(COMPOSE_TEST) down -v
