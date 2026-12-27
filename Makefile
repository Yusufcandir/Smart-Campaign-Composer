COMPOSE_TEST = docker compose -p campaign-test -f docker-compose.test.yml
COMPOSE_EVAL = docker compose -p campaign-eval -f docker-compose.eval.yml

.PHONY: test eval

# Test başarısız olursa container'lar incelenebilsin diye kalır; ilk satır sonraki çalıştırmada temizler.
test:
	$(COMPOSE_TEST) down -v
	$(COMPOSE_TEST) build
	$(COMPOSE_TEST) run --rm web-test
	$(COMPOSE_TEST) run --rm test
	$(COMPOSE_TEST) down -v

# Gerçek Claude'a ücretli istek atar. Ayar örneği: make eval EVAL_REPEAT=3 EVAL_SEGMENT_EFFORT=medium
eval:
	$(COMPOSE_EVAL) down -v
	$(COMPOSE_EVAL) build
	$(COMPOSE_EVAL) run --rm eval
	$(COMPOSE_EVAL) down -v
