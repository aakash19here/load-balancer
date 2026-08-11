SERVICE ?= web1

up:
	docker compose up -d

debug:
	docker compose up 

down:
	docker compose down

stop: 
	docker compose stop $(SERVICE)
