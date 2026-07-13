.PHONY: native test clean

CORE_BUILD := external/core/build-go

native:
	cmake -S external/core -B $(CORE_BUILD) \
		-DCMAKE_BUILD_TYPE=Release \
		-DBARQ_BUILD_LIB_ONLY=ON \
		-DBARQ_ENABLE_SYNC=ON
	cmake --build $(CORE_BUILD) --target BarqFFIStatic -j

test: native
	go test ./...

clean:
	cmake -E remove_directory $(CORE_BUILD)
