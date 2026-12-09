.PHONY: build run test web clean

BIN := bin/omniroute

## build: 编译单一可执行文件（含已构建的前端）
build:
	go build -o $(BIN) ./cmd/omniroute

## run: 编译并在一个进程内启动全部组件
run: build
	$(BIN) all

## test: 运行全部测试
test:
	go vet ./...
	go test ./...

## web: 构建前端并嵌入可执行文件
web:
	cd web && npm install && npm run build
	rm -rf cmd/omniroute/webdist && mkdir -p cmd/omniroute/webdist
	cp -r web/dist/. cmd/omniroute/webdist/
	touch cmd/omniroute/webdist/.gitkeep

## clean: 清理构建产物和运行数据
clean:
	rm -rf bin data
