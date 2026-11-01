package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wikiBase = "/-_-api/v1/owners/acme/projects/widgets/wiki"

// 서버의 위키 REST(X-17, D-60)를 그대로 흉내 내는 시험이다. 응답 모양은 서버의 ExternalWikiApiController와 같다.

func TestWikiList_PrintsTitles(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/pages", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		_, _ = w.Write([]byte(`{"pages":[{"name":"Home","title":"Home"},{"name":"Install-Guide","title":"Install Guide"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "Home")
	assert.Contains(t, out, "Install Guide")
}

func TestWikiList_NoPages_PrintsPlaceholder(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"pages":[]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "위키 페이지가 없습니다")
}

func TestWikiList_QueryFlag_SendsQParam(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "guid", r.URL.Query().Get("q"))
		_, _ = w.Write([]byte(`{"pages":[{"name":"Install-Guide","title":"Install Guide"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--query", "guid")

	require.NoError(t, err)
	assert.Contains(t, out, "Install Guide")
}

func TestWikiList_JSONFlag_FiltersFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"pages":[{"name":"Home","title":"Home"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json", "name")

	require.NoError(t, err)
	assert.Contains(t, out, `"name"`)
	assert.NotContains(t, out, `"title"`)
}

func TestWikiView_SpaceTitle_IsPathEscapedAndPrintsContent(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/pages/Install%20Guide", r.URL.EscapedPath())
		_, _ = w.Write([]byte(`{"page":{"name":"Install-Guide","title":"Install Guide","content":"설치 안내"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "view", "Install Guide", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "설치 안내")
}

func TestWikiView_RevisionFlag_SendsRevision(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "abc1234", r.URL.Query().Get("revision"))
		_, _ = w.Write([]byte(`{"page":{"name":"Home","title":"Home","content":"옛 내용"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "view", "Home", "--revision", "abc1234", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "옛 내용")
}

func TestWikiView_JSONFlag_FiltersFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"page":{"name":"Home","title":"Home","content":"내용"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "view", "Home", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json", "content")

	require.NoError(t, err)
	assert.Contains(t, out, `"content"`)
	assert.NotContains(t, out, `"title"`)
}

func TestWikiView_NotFound_ReturnsError(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no wiki page by request"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "wiki", "view", "Nope", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no wiki page by request")
}

func TestWikiCreate_SendsTitleContentAndMessage(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, wikiBase+"/pages", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"page":{"name":"My-Page","title":"My Page"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "create", "My Page", "--content", "# 안녕", "--message", "첫 글",
		"--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "My Page", gotBody["title"])
	assert.Equal(t, "# 안녕", gotBody["content"])
	assert.Equal(t, "첫 글", gotBody["message"])
	assert.Contains(t, out, "생성됨")
	assert.Contains(t, out, "My-Page")
}

func TestWikiCreate_ContentFile_ReadsFromFile(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "page.md")
	require.NoError(t, os.WriteFile(file, []byte("파일에서 읽은 본문"), 0o600))
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"page":{"name":"A","title":"A"}}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "wiki", "create", "A", "--content-file", file, "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "파일에서 읽은 본문", gotBody["content"])
}

func TestWikiCreate_ContentFileStdin_ReadsStandardInput(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"page":{"name":"A","title":"A"}}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "표준입력 본문", "wiki", "create", "A", "--content-file", "-", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "표준입력 본문", gotBody["content"])
}

func TestWikiCreate_ContentAndContentFileTogether_Errors(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "wiki", "create", "A", "--content", "x", "--content-file", "y.md", "--server", "http://localhost:1", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "함께 쓸 수 없습니다")
}

func TestWikiCreate_Conflict_ReturnsServerMessage(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"message":"a wiki page with the same name exists"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "wiki", "create", "A", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "same name")
}

func TestWikiEdit_Content_SendsPatchWithoutTitle(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, wikiBase+"/pages/Home", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"page":{"name":"Home","title":"Home"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "edit", "Home", "--content", "새 본문", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "새 본문", gotBody["content"])
	assert.NotContains(t, gotBody, "title")
	assert.Contains(t, out, "수정됨")
}

func TestWikiEdit_NewTitleOnly_SendsRenameWithoutContent(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"page":{"name":"New-Name","title":"New Name"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "edit", "Old", "--new-title", "New Name", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "New Name", gotBody["title"])
	assert.NotContains(t, gotBody, "content")
	assert.Contains(t, out, "New-Name")
}

func TestWikiEdit_RequiresTitleOrContent(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "wiki", "edit", "Home", "--server", "http://localhost:1", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "--new-title")
}

func TestWikiDelete_SendsMessage(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodDelete, r.Method)
		assert.Equal(t, wikiBase+"/pages/Home", r.URL.Path)
		assert.Equal(t, "정리", r.URL.Query().Get("message"))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "delete", "Home", "--message", "정리", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "삭제")
}

func TestWikiHistory_PrintsRevisionsAndSendsPaging(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/pages/Home/history", r.URL.Path)
		assert.Equal(t, "1", r.URL.Query().Get("page"))
		assert.Equal(t, "5", r.URL.Query().Get("size"))
		_, _ = w.Write([]byte(`{"history":[{"id":"abcdef1234567890","message":"홈 고치기","author":{"name":"Bob"},"date":"2026-11-01T10:00:00+0900"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "history", "Home", "--page", "1", "--page-size", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "abcdef1")
	assert.Contains(t, out, "Bob")
	assert.Contains(t, out, "홈 고치기")
}

func TestWikiHistory_Empty_PrintsPlaceholder(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"history":[]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "history", "Home", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "히스토리가 없습니다")
}

func TestWikiDiff_SendsCommitAndPrintsDiff(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/pages/Home/diff", r.URL.Path)
		assert.Equal(t, "abc123", r.URL.Query().Get("commit"))
		_, _ = w.Write([]byte(`{"diff":"@@ -1 +1 @@\n-a\n+b\n"}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "diff", "abc123", "Home", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "-a")
	assert.Contains(t, out, "+b")
}

func TestWikiCompare_SendsFromAndTo(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/pages/Home/diff", r.URL.Path)
		assert.Equal(t, "aaa", r.URL.Query().Get("from"))
		assert.Equal(t, "bbb", r.URL.Query().Get("to"))
		_, _ = w.Write([]byte(`{"diff":"-old\n+new\n"}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "compare", "aaa", "bbb", "Home", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "-old")
	assert.Contains(t, out, "+new")
}

func TestWikiAttach_UploadsMultipartAndPrintsMarkdown(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "photo.png")
	require.NoError(t, os.WriteFile(file, []byte("PNGDATA"), 0o600))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, wikiBase+"/files", r.URL.Path)
		assert.Contains(t, r.Header.Get("Content-Type"), "multipart/form-data")
		require.NoError(t, r.ParseMultipartForm(1<<20))
		f, header, err := r.FormFile("file")
		require.NoError(t, err)
		data, _ := io.ReadAll(f)
		assert.Equal(t, "photo.png", header.Filename)
		assert.Equal(t, "PNGDATA", string(data))
		assert.Equal(t, "그림 추가", r.FormValue("message"))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"file":{"name":"photo.png","path":"uploads/photo.png","size":7,"markdown":"![photo.png](uploads/photo.png)"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "attach", file, "--message", "그림 추가", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "![photo.png](uploads/photo.png)")
}

func TestWikiAttach_NameFlagOverridesFileName(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "tmp123.bin")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseMultipartForm(1<<20))
		_, header, err := r.FormFile("file")
		require.NoError(t, err)
		assert.Equal(t, "guide.pdf", header.Filename)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"file":{"name":"guide.pdf","path":"uploads/guide.pdf","size":1,"markdown":"[guide.pdf](uploads/guide.pdf)"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "attach", file, "--name", "guide.pdf", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "[guide.pdf](uploads/guide.pdf)")
}

func TestWikiAttach_MissingFile_ReturnsError(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "wiki", "attach", "/no/such/file.png", "--server", "http://localhost:1", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "file.png")
}

func TestWikiFile_DownloadsToStdout(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wikiBase+"/files/photo.png", r.URL.Path)
		_, _ = w.Write([]byte("PNGDATA"))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "wiki", "file", "photo.png", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, "PNGDATA", out)
}
