package main

import (
	"bytes"
	"io/ioutil"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBasicFunctionality(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("./fb2index", "-r", "testdata")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	time.Sleep(1 * time.Second)

	// Index page

	resp, err := http.Get("http://localhost:8080/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal("want HTTP OK, got", resp.StatusCode)
	}
	data, err := ioutil.ReadAll(resp.Body)
	if !bytes.Contains(data, []byte("</html>")) {
		t.Fatal("got incomplete HTML")
	}
	if !bytes.Contains(data, []byte(`<div class="book">`)) {
		t.Fatal("want a book in the list, got none")
	}

	// Book page

	resp, err = http.Get("http://localhost:8080/b?id=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal("want HTTP OK, got", resp.StatusCode)
	}
	data, err = ioutil.ReadAll(resp.Body)
	if !bytes.Contains(data, []byte("</html>")) {
		t.Fatal("got incomplete HTML")
	}
	if !bytes.Contains(data, []byte(`<div class="annotation">`)) {
		t.Fatal("want an annotation, got none")
	}
	if !bytes.Contains(data, []byte(`Это тестовый файл FictionBook 2.0`)) {
		t.Fatal("want annotation to contain `Это тестовый файл FictionBook 2.0`")
	}

	// Search

	resp, err = http.Post("http://localhost:8080/search", "application/x-www-form-urlencoded", strings.NewReader("query=войны"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal("want HTTP OK, got", resp.StatusCode)
	}
	data, err = ioutil.ReadAll(resp.Body)
	if !bytes.Contains(data, []byte("</html>")) {
		t.Fatal("got incomplete HTML")
	}
	if !bytes.Contains(data, []byte(`<div class="book">`)) {
		t.Fatal("want a search result, got none")
	}
	if !bytes.Contains(data, []byte(`<a class="book-link" href="/b?id=1">Война и мир</a>`)) {
		t.Fatal("want a link to the found book, got none")
	}
}
