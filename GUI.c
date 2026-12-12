/* GUI.c - Advanced Win32 GUI for the document search engine.
 *
 * Layout:
 *   Top    : search box + Search / Clear / Benchmark buttons
 *   Left   : DOCUMENTS - full collection list (ID | Document | Size)
 *   Right  : RESULTS - ranked matches (# | ID | Document | Hits | Score)
 *            PREVIEW - selected document's text (with a header line)
 *   Bottom : status bar (document count / size / index terms)
 *
 * Build:
 *   windres GUI.rc -o GUI-res.o
 *   gcc GUI-res.o GUI.c document.c index.c tokenizer.c -o GUI.exe -mwindows -lcomctl32 -lcomdlg32
 */

#include <windows.h>
#include <commctrl.h>
#include <commdlg.h>
#include <share.h>
#define ID_SAVE 114
#define ID_LIMIT 115
#define ID_BATCH 116
#define SCORE_COLUMN 4
static HWND limit_box;
static int score_ascending;
#include <stdio.h>
#include <string.h>
#include <ctype.h>
#include <time.h>

#include "document.h"
#include "index.h"
#include "tokenizer.h"

#define ID_SEARCHBOX 101
#define ID_SEARCHBTN 102
#define ID_CLEARBTN  103
#define ID_BENCHBTN  104
#define ID_DOCLIST   105
#define ID_RESLIST   106
#define ID_PREVIEW   107
#define ID_DOCLBL    108
#define ID_RESLBL    109
#define ID_PREVLBL   110
#define ID_STATUS    111
#define ID_STATUS2   112
#define ID_MODE      113

#define MAX_WORDS 16
#define WORD_LEN  64

/* ---- global state ---- */
static HWND g_search, g_doclist, g_reslist, g_preview, g_mode;
static HWND g_doclbl, g_reslbl, g_prevlbl, g_status, g_status2;

static Collection    g_col;
static InvertedIndex g_idx;
static int           g_ready = 0;

static double g_build_ms = 0.0;
static size_t g_bytes    = 0;

static int   *g_id2idx = NULL;
static int    g_maxid  = 0;

// Hits count distinct query words for Any/All filtering. Scores determine result order.
static int *g_hits;
static int   *g_scores = NULL;
static int   *g_rank_pos = NULL;
static size_t g_result_count = 0;
static int    g_last_words = 0;   /* number of distinct query words */

/* ------------------------------------------------------------------ */
/* helpers                                                             */
/* ------------------------------------------------------------------ */

static void commas(long n, char *out)
{
    char tmp[32];
    int len = sprintf(tmp, "%ld", n);
    int o = 0;
    for (int i = 0; i < len; i++)
    {
        if (i > 0 && (len - i) % 3 == 0) out[o++] = ',';
        out[o++] = tmp[i];
    }
    out[o] = '\0';
}

static void format_size(size_t b, char *out)
{
    if (b < 1024)                 sprintf(out, "%zu B", b);
    else if (b < 1024 * 1024)     sprintf(out, "%.1f KB", (double)b / 1024.0);
    else                          sprintf(out, "%.1f MB", (double)b / (1024.0 * 1024.0));
}

static int parse_query(const char *query, char words[][WORD_LEN])
{
    int count = 0;
    size_t pos = 0;
    char buf[WORD_LEN];

    for (size_t i = 0; ; i++)
    {
        unsigned char ch = (unsigned char)query[i];
        if (isalnum(ch))
        {
            if (pos < WORD_LEN - 1) buf[pos++] = (char)tolower(ch);
        }
        else
        {
            if (pos > 0)
            {
                buf[pos] = '\0';
                int dup = 0;
                for (int k = 0; k < count; k++)
                    if (strcmp(words[k], buf) == 0) { dup = 1; break; }
                if (!dup && count < MAX_WORDS) strcpy(words[count++], buf);
                pos = 0;
            }
            if (ch == '\0') break;
        }
    }
    return count;
}

static int gui_find_term(const char *term)
{
    for (size_t i = 0; i < g_idx.count; i++)
        if (strcmp(g_idx.entries[i].term, term) == 0) return (int)i;
    return -1;
}

static int word_frequency(const char *text, const char *word)
{
    int frequency = 0;
    size_t i = 0, wlen = strlen(word);
    while (text[i] != '\0')
    {
        if (isalnum((unsigned char)text[i]))
        {
            size_t start = i;
            while (text[i] != '\0' && isalnum((unsigned char)text[i])) i++;
            if (i - start == wlen)
            {
                int match = 1;
                for (size_t k = 0; k < wlen; k++)
                    if (tolower((unsigned char)text[start + k]) != word[k]) { match = 0; break; }
                if (match) frequency++;
            }
        }
        else i++;
    }
    return frequency;
}

static void rank_inverted(char words[][WORD_LEN], int nwords)
{
    for (size_t i = 0; i < g_col.count; i++) g_scores[i] = g_hits[i] = 0;
    for (int w = 0; w < nwords; w++)
    {
        int e = gui_find_term(words[w]);
        if (e < 0) continue;
        IndexEntry *en = &g_idx.entries[e];
        int weight = term_weight(g_col.count, en->document_count);
        for (size_t d = 0; d < en->document_count; d++)
        {
            int id = en->document_ids[d];
            if (id >= 0 && id <= g_maxid && g_id2idx[id] >= 0) {
                g_hits[g_id2idx[id]]++;
                g_scores[g_id2idx[id]] += term_score(en->frequencies[d], weight);
            }
        }
    }
}

static void rank_linear(char words[][WORD_LEN], int nwords)
{
    int weights[MAX_WORDS];
    for (int w = 0; w < nwords; w++) {
        const IndexEntry *entry = lookup_term(&g_idx, words[w]);
        weights[w] = entry ? term_weight(g_col.count, entry->document_count) : 0;
    }
    for (size_t i = 0; i < g_col.count; i++)
    {
        int score = 0;
        g_hits[i] = 0;
        const char *text = g_col.documents[i].text;
        if (text != NULL)
            for (int w = 0; w < nwords; w++)
            {
                int frequency = word_frequency(text, words[w]);
                g_hits[i] += frequency > 0;
                score += term_score(frequency, weights[w]);
            }
        g_scores[i] = score;
    }
}

/* ------------------------------------------------------------------ */
/* preview                                                             */
/* ------------------------------------------------------------------ */

static char last_query[256], last_terms[MAX_WORDS][WORD_LEN];
static int last_all;
static HWND save_button;

// Built from the last submitted query so edits and benchmarks cannot change a report.
static int explain_score(int pos, char details[4096])
{
    int total = 0;
    size_t used = 0;
    details[0] = 0;
    for (int w = 0; w < g_last_words; w++) {
        const IndexEntry *entry = lookup_term(&g_idx, last_terms[w]);
        if (!entry) continue;
        for (size_t d = 0; d < entry->document_count; d++) {
            if (entry->document_ids[d] != g_col.documents[pos].id) continue;
            int frequency = entry->frequencies[d];
            int weight = term_weight(g_col.count, entry->document_count);
            int points = term_score(frequency, weight);
            total += points;
            used += sprintf(details + used,
                "  %s (%d occurrences): weight %d x multiplier %d = %d\r\n",
                last_terms[w], frequency, weight, term_score(frequency, 1), points);
            break;
        }
    }
    return total;
}

static int write_search_timings(FILE *file);

static void save_report(HWND owner)
{
    if (!g_last_words) return;
    wchar_t path[MAX_PATH] = L"report.txt";
    OPENFILENAMEW dialog = {0};
    dialog.lStructSize = sizeof dialog;
    dialog.hwndOwner = owner;
    dialog.lpstrFilter = L"Text report (*.txt)\0*.txt\0";
    dialog.lpstrFile = path;
    dialog.nMaxFile = MAX_PATH;
    dialog.lpstrDefExt = L"txt";
    dialog.Flags = OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR;
    if (!GetSaveFileNameW(&dialog)) return;
    FILE *file = _wfopen(path, L"wb");
    int ok = 0;
    if (file) {
        fprintf(file, "Query: %s\r\nMethod: Inverted index (%s)\r\nMatches: %zu\r\n",
                last_query, last_all ? "All" : "Any", g_result_count);
        int timed = write_search_timings(file);
        for (size_t r = 0; r < g_result_count; r++) {
            int pos = g_rank_pos[r];
            const Document *doc = &g_col.documents[pos];
            char details[4096];
            int score = explain_score(pos, details);
            fprintf(file, "\r\n%zu. %s (ID %d) - Score %d\r\n%s",
                    r + 1, doc->filename, doc->id, score, details);
        }
        ok = timed && !ferror(file);
        if (fclose(file) != 0) ok = 0;
    }
    MessageBox(owner, ok ? "Report saved." : "Could not write the complete report.",
               "Save Report", MB_OK | (ok ? MB_ICONINFORMATION : MB_ICONERROR));
}

static void preview_doc(int pos, int show_score)
{
    if (pos < 0 || (size_t)pos >= g_col.count) return;
    const Document *doc = &g_col.documents[pos];

    char lbl[512];
    char cc[32];
    commas((long)doc->text_length, cc);
    sprintf(lbl, "PREVIEW   -   #%d  %s   -   %s characters",
            doc->id, doc->filename, cc);
    SetWindowText(g_prevlbl, lbl);

    const char *text = doc->text;
    if (text == NULL) { SetWindowText(g_preview, ""); return; }

    size_t n = strlen(text);
    if (n > 60000) n = 60000;
    char details[4096] = "";
    int score = show_score ? explain_score(pos, details) : 0;
    char *buf = malloc(n * 2 + strlen(details) + 100);
    if (buf == NULL) { SetWindowText(g_preview, text); return; }

    size_t o = show_score ? (size_t)sprintf(buf, "Score: %d\r\n%s\r\n", score, details) : 0;
    for (size_t i = 0; i < n; i++)
    {
        if (text[i] == '\n' && (i == 0 || text[i - 1] != '\r')) buf[o++] = '\r';
        buf[o++] = text[i];
    }
    buf[o] = '\0';
    SetWindowText(g_preview, buf);
    free(buf);
}

/* ------------------------------------------------------------------ */
/* search                                                              */
/* ------------------------------------------------------------------ */

static int compare_positions(const void *left, const void *right)
{
    int a = *(const int *)left, b = *(const int *)right;
    if (g_scores[a] != g_scores[b]) return g_scores[a] > g_scores[b] ? -1 : 1;
    int x = g_col.documents[a].id, y = g_col.documents[b].id;
    return (x > y) - (x < y);
}

// Reverse the score comparison while keeping smaller document IDs first on ties.
static int compare_positions_ascending(const void *left, const void *right)
{
    int a = *(const int *)left, b = *(const int *)right;
    if (g_scores[a] != g_scores[b]) return g_scores[a] < g_scores[b] ? -1 : 1;
    return compare_positions(left, right);
}

static size_t collect_ranked(int *positions, int required_hits)
{
    size_t count = 0;
    for (size_t i = 0; i < g_col.count; i++)
        if (g_hits[i] >= required_hits) positions[count++] = (int)i;
    qsort(positions, count, sizeof *positions, compare_positions);
    return count;
}

// Time both methods on the last submitted query, including filtering and sorting.
static int write_search_timings(FILE *file)
{
    LARGE_INTEGER hz, start, end;
    int *positions = malloc(g_col.count * sizeof *positions);
    if (!positions || !QueryPerformanceFrequency(&hz)) {
        free(positions);
        return 0;
    }

    int required_hits = last_all ? g_last_words : 1;
    QueryPerformanceCounter(&start);
    rank_linear(last_terms, g_last_words);
    collect_ranked(positions, required_hits);
    QueryPerformanceCounter(&end);
    double linear_ms = 1000.0 * (end.QuadPart - start.QuadPart) / hz.QuadPart;

    QueryPerformanceCounter(&start);
    rank_inverted(last_terms, g_last_words);
    collect_ranked(positions, required_hits);
    QueryPerformanceCounter(&end);
    double indexed_ms = 1000.0 * (end.QuadPart - start.QuadPart) / hz.QuadPart;
    free(positions);

    return fprintf(file, "Search timing (one run each at export, including scoring, filtering and sorting)\r\n"
                         "Inverted index search: %.6f ms\r\nLinear search: %.6f ms\r\n",
                   indexed_ms, linear_ms) >= 0;
}

// Keep all matches for export. The Top K setting limits only the rows displayed.
static void show_sorted_results(void)
{

    qsort(g_rank_pos, g_result_count, sizeof *g_rank_pos,
          score_ascending ? compare_positions_ascending : compare_positions);
    ListView_DeleteAllItems(g_reslist);
    SetWindowText(g_preview, "");
    SetWindowText(g_prevlbl, "PREVIEW");
    int choice = (int)SendMessage(limit_box, CB_GETCURSEL, 0, 0);
    size_t limit = choice == 0 ? 5 : choice == 1 ? 10 : g_result_count;
    size_t shown = g_result_count < limit ? g_result_count : limit;

    /* look up each query word's index entry once (for the Matched column) */
    int wentry[MAX_WORDS];
    for (int w = 0; w < g_last_words; w++) wentry[w] = gui_find_term(last_terms[w]);

    for (size_t r = 0; r < shown; r++)
    {
        int pos = g_rank_pos[r];
        char num[24], idbuf[16], hits[24], score[16];
        sprintf(num, "%zu", r + 1);
        sprintf(idbuf, "%d", g_col.documents[pos].id);
        sprintf(hits, "%d / %d", g_hits[pos], g_last_words);
        sprintf(score, "%d", g_scores[pos]);

        /* build "Matched": the query words this document actually contains,
           in the order they were typed (e.g. only "by", or "by him") */
        char matched[MAX_WORDS * (WORD_LEN + 1)];
        matched[0] = '\0';
        int docid = g_col.documents[pos].id;
        for (int w = 0; w < g_last_words; w++)
        {
            if (wentry[w] < 0) continue;
            IndexEntry *en = &g_idx.entries[wentry[w]];
            int has = 0;
            for (size_t d = 0; d < en->document_count; d++)
                if (en->document_ids[d] == docid) { has = 1; break; }
            if (has)
            {
                if (matched[0] != '\0') strcat(matched, " ");
                strcat(matched, last_terms[w]);
            }
        }

        LVITEM lvi;
        memset(&lvi, 0, sizeof(lvi));
        lvi.mask = LVIF_TEXT;
        lvi.iItem = (int)r;
        lvi.pszText = num;
        ListView_InsertItem(g_reslist, &lvi);
        ListView_SetItemText(g_reslist, (int)r, 1, idbuf);
        ListView_SetItemText(g_reslist, (int)r, 2, g_col.documents[pos].filename);
        ListView_SetItemText(g_reslist, (int)r, 3, hits);
        ListView_SetItemText(g_reslist, (int)r, 4, score);
        ListView_SetItemText(g_reslist, (int)r, 5, matched);
    }

    char lbl[64];
    sprintf(lbl, "Showing %zu of %zu matches", shown, g_result_count);
    SetWindowText(g_reslbl, lbl);
}

static void do_search(void)
{
    char query[256];
    char words[MAX_WORDS][WORD_LEN];

    if (!g_ready) return;
    GetWindowText(g_search, query, sizeof(query));

    int nwords = parse_query(query, words);
    strcpy(last_query, query);
    memcpy(last_terms, words, nwords * sizeof words[0]);
    g_last_words = nwords;
    EnableWindow(save_button, nwords > 0);
    SetWindowText(g_preview, "");
    SetWindowText(g_prevlbl, "PREVIEW");
    ListView_DeleteAllItems(g_reslist);
    g_result_count = 0;

    if (nwords == 0)
    {
        SetWindowText(g_reslbl, "RESULTS   -   0 matches");
        return;
    }

    rank_inverted(words, nwords);

    /* OR (Any) keeps docs with >= 1 word; AND (All) needs every distinct word */
    int mode = (int)SendMessage(g_mode, CB_GETCURSEL, 0, 0);
    last_all = mode == 1;
    int need = (mode == 1) ? nwords : 1;

    for (size_t i = 0; i < g_col.count; i++)
        if (g_hits[i] >= need) g_rank_pos[g_result_count++] = (int)i;
    show_sorted_results();
}

static void do_clear(void)
{
    g_last_words = 0;
    EnableWindow(save_button, FALSE);
    SetWindowText(g_search, "");
    ListView_DeleteAllItems(g_reslist);
    SetWindowText(g_preview, "");
    SetWindowText(g_prevlbl, "PREVIEW");
    SetWindowText(g_reslbl, "RESULTS   -   0 matches");
    g_result_count = 0;
}

// Compare every ranked document and score for each query before writing its CSV row.
static int benchmark_queries(FILE *input, FILE *csv, int all)
{
    int *indexed = malloc(g_col.count * sizeof *indexed);
    int *linear = malloc(g_col.count * sizeof *linear);
    int *scores = malloc(g_col.count * sizeof *scores);
    int ok = indexed && linear && scores;
    LARGE_INTEGER hz, start, middle, end;
    if (!QueryPerformanceFrequency(&hz)) ok = 0;
    fprintf(csv, "query,mode,index_matches,linear_matches,same_ids_and_scores,index_ms,linear_ms\n");
    char line[258];
    while (ok && fgets(line, sizeof line, input)) {
        line[strcspn(line, "\r\n")] = 0;
        if (strlen(line) > 255) { ok = 0; break; }
        char words[MAX_WORDS][WORD_LEN];
        int n = parse_query(line, words);
        if (!n) continue;
        int need = all ? n : 1;
        QueryPerformanceCounter(&start);
        rank_inverted(words, n);
        size_t ni = collect_ranked(indexed, need);
        QueryPerformanceCounter(&middle);
        for (size_t i = 0; i < ni; i++) scores[i] = g_scores[indexed[i]];
        double index_ms = 1000.0 * (middle.QuadPart-start.QuadPart) / hz.QuadPart;
        QueryPerformanceCounter(&start);
        rank_linear(words, n);
        size_t nl = collect_ranked(linear, need);
        QueryPerformanceCounter(&end);
        int equal = ni == nl;
        for (size_t i = 0; equal && i < ni; i++)
            equal = indexed[i] == linear[i] && scores[i] == g_scores[linear[i]];
        fputc('"', csv);
        for (const char *c = line; *c; c++) {
            if (*c == '"') fputc('"', csv);
            fputc(*c, csv);
        }
        fprintf(csv, "\",%s,%zu,%zu,%s,%.6f,%.6f\n", all ? "All" : "Any",
                ni, nl, equal ? "yes" : "no", index_ms,
                1000.0 * (end.QuadPart-start.QuadPart) / hz.QuadPart);
        if (ferror(csv)) ok = 0;
    }
    free(indexed);
    free(linear);
    free(scores);
    if (g_last_words) rank_inverted(last_terms, g_last_words);
    return ok && !ferror(input) && !ferror(csv);
}

static void batch_dialog(HWND owner)
{
    if (!g_ready) return;
    wchar_t source[MAX_PATH] = L"", output[MAX_PATH] = L"benchmark.csv";
    OPENFILENAMEW dialog = {0};
    dialog.lStructSize = sizeof dialog;
    dialog.hwndOwner = owner;
    dialog.lpstrTitle = L"Choose a text file with one query per line";
    dialog.lpstrFilter = L"Query files (*.txt)\0*.txt\0All files\0*.*\0";
    dialog.lpstrFile = source;
    dialog.nMaxFile = MAX_PATH;
    dialog.Flags = OFN_FILEMUSTEXIST | OFN_NOCHANGEDIR;
    if (!GetOpenFileNameW(&dialog)) return;
    dialog.lpstrTitle = L"Save benchmark results";
    dialog.lpstrFile = output;
    dialog.lpstrDefExt = L"csv";
    dialog.lpstrFilter = L"CSV files\0*.csv\0";
    dialog.Flags = OFN_OVERWRITEPROMPT | OFN_NOCHANGEDIR | OFN_PATHMUSTEXIST;
    if (!GetSaveFileNameW(&dialog)) return;
    FILE *input = _wfsopen(source, L"r", _SH_DENYWR);
    FILE *csv = input ? _wfopen(output, L"w") : NULL;
    int ok = csv && benchmark_queries(input, csv, SendMessage(g_mode, CB_GETCURSEL, 0, 0) == 1);
    if (csv && fclose(csv)) ok = 0;
    if (input) fclose(input);
    MessageBox(owner, ok ? "Benchmark CSV saved." :
        "Benchmark incomplete. Check the file paths and limit each query to 255 characters.",
        "Batch Benchmark", MB_OK | (ok ? MB_ICONINFORMATION : MB_ICONERROR));
}

static void do_benchmark(void)
{
    char query[256];
    char words[MAX_WORDS][WORD_LEN];

    if (!g_ready) return;
    GetWindowText(g_search, query, sizeof(query));
    int nwords = parse_query(query, words);
    if (nwords == 0)
    {
        MessageBox(NULL, "Type a query first, then press Benchmark.",
                   "Benchmark", MB_OK | MB_ICONINFORMATION);
        return;
    }

    const int inv_runs = 20, lin_runs = 5;

    clock_t s1 = clock();
    for (int r = 0; r < inv_runs; r++) rank_inverted(words, nwords);
    clock_t e1 = clock();

    clock_t s2 = clock();
    for (int r = 0; r < lin_runs; r++) rank_linear(words, nwords);
    clock_t e2 = clock();

    double inv_ms = ((double)(e1 - s1) / CLOCKS_PER_SEC) * 1000.0 / inv_runs;
    double lin_ms = ((double)(e2 - s2) / CLOCKS_PER_SEC) * 1000.0 / lin_runs;
    double speedup = (inv_ms > 0.0) ? (lin_ms / inv_ms) : 0.0;

    char docs[32], terms[32], msg[600];
    commas((long)g_col.count, docs);
    commas((long)g_idx.count, terms);

    sprintf(msg,
        "Query: \"%s\"\n\n"
        "Documents    : %s\n"
        "Index terms  : %s\n"
        "Index build time : %.1f s\n\n"
        "Inverted index : %.4f ms / query  (%d runs)\n"
        "Linear search  : %.4f ms / query  (%d runs)\n"
        "Speed-up       : %.1fx\n\n"
        "Both methods weight term frequency by corpus rarity.",
        query, docs, terms, g_build_ms / 1000.0,
        inv_ms, inv_runs, lin_ms, lin_runs, speedup);

    if (g_last_words) rank_inverted(last_terms, g_last_words);
    MessageBox(NULL, msg, "Benchmark - inverted index vs linear search",
               MB_OK | MB_ICONINFORMATION);
}

/* ------------------------------------------------------------------ */
/* loading + populate + layout                                         */
/* ------------------------------------------------------------------ */

static void populate_documents(void)
{
    for (size_t i = 0; i < g_col.count; i++)
    {
        char idbuf[16], sz[24];
        sprintf(idbuf, "%d", g_col.documents[i].id);
        format_size(g_col.documents[i].text_length, sz);

        LVITEM lvi;
        memset(&lvi, 0, sizeof(lvi));
        lvi.mask = LVIF_TEXT;
        lvi.iItem = (int)i;
        lvi.pszText = idbuf;
        ListView_InsertItem(g_doclist, &lvi);
        ListView_SetItemText(g_doclist, (int)i, 1, g_col.documents[i].filename);
        ListView_SetItemText(g_doclist, (int)i, 2, sz);
    }

    char lbl[48];
    char dc[32];
    commas((long)g_col.count, dc);
    sprintf(lbl, "DOCUMENTS   -   %s", dc);
    SetWindowText(g_doclbl, lbl);
}

static void load_everything(void)
{
    init_collection(&g_col);
    init_index(&g_idx);

    int loaded = load_collection(&g_col, "manifest.txt", "documents");
    if (loaded <= 0)
    {
        SetWindowText(g_status, "Could not load documents (need manifest.txt + documents folder).");
        return;
    }

    for (size_t i = 0; i < g_col.count; i++)
    {
        g_bytes += g_col.documents[i].text_length;
        if (g_col.documents[i].id > g_maxid) g_maxid = g_col.documents[i].id;
    }

    g_id2idx = (int *)malloc(sizeof(int) * (g_maxid + 1));
    for (int i = 0; i <= g_maxid; i++) g_id2idx[i] = -1;
    for (size_t i = 0; i < g_col.count; i++) g_id2idx[g_col.documents[i].id] = (int)i;

    g_hits = calloc(g_col.count, sizeof *g_hits);
    g_scores   = (int *)malloc(sizeof(int) * g_col.count);
    g_rank_pos = (int *)malloc(sizeof(int) * g_col.count);

    clock_t s = clock();
    int ok = build_index(&g_idx, &g_col);
    clock_t e = clock();
    g_build_ms = ((double)(e - s) / CLOCKS_PER_SEC) * 1000.0;

    if (!ok || !g_hits || !g_scores || !g_rank_pos || !g_id2idx)
    {
        SetWindowText(g_status, "Failed to build the index.");
        return;
    }

    g_ready = 1;
    populate_documents();

    char l[96], l2[48], dc[32], tc[32], mb[24];
    commas((long)g_col.count, dc);
    commas((long)g_idx.count, tc);
    format_size(g_bytes, mb);
    sprintf(l, "%s documents   -   %s", dc, mb);
    sprintf(l2, "%s index terms", tc);
    SetWindowText(g_status, l);
    SetWindowText(g_status2, l2);
}

static void do_layout(HWND hwnd)
{
    RECT rc;
    GetClientRect(hwnd, &rc);
    int W = rc.right, H = rc.bottom;

    int pad = 10, top = 10, rowh = 26, status_h = 22, lblh = 18, bw = 90, gap = 6;

    int combo_w = 110;
    int save_x = W - pad - bw;
    MoveWindow(save_button, save_x, top, bw, rowh, TRUE);
    int bx3 = save_x - gap - bw;
    int bx2 = bx3 - gap - bw;
    int bx1 = bx2 - gap - bw;
    int batch_x = bx1 - gap - bw;
    MoveWindow(GetDlgItem(hwnd, ID_BATCH), batch_x, top, bw, rowh, TRUE);
    int limit_x = batch_x - gap - 76;
    MoveWindow(limit_box, limit_x, top, 76, 120, TRUE);
    int cmbx = limit_x - gap - combo_w;
    MoveWindow(g_search, pad, top, cmbx - gap - pad, rowh, TRUE);
    MoveWindow(g_mode, cmbx, top, combo_w, 200, TRUE);
    MoveWindow(GetDlgItem(hwnd, ID_SEARCHBTN), bx1, top, bw, rowh, TRUE);
    MoveWindow(GetDlgItem(hwnd, ID_CLEARBTN),  bx2, top, bw, rowh, TRUE);
    MoveWindow(GetDlgItem(hwnd, ID_BENCHBTN),  bx3, top, bw, rowh, TRUE);

    int body_top = top + rowh + pad;
    int body_bot = H - status_h - pad;
    int body_h   = body_bot - body_top;
    int left_w   = (W - pad * 3) * 40 / 100;
    int right_x  = pad * 2 + left_w;
    int right_w  = W - pad - right_x;

    /* left: documents */
    MoveWindow(g_doclbl,  pad, body_top, left_w, lblh, TRUE);
    MoveWindow(g_doclist, pad, body_top + lblh + 2, left_w, body_h - lblh - 2, TRUE);

    /* right: results (top) + preview (bottom) */
    int res_h = (body_h - lblh * 2 - 8) * 55 / 100;
    MoveWindow(g_reslbl,  right_x, body_top, right_w, lblh, TRUE);
    MoveWindow(g_reslist, right_x, body_top + lblh + 2, right_w, res_h, TRUE);

    int prev_lbl_y = body_top + lblh + 2 + res_h + 6;
    MoveWindow(g_prevlbl, right_x, prev_lbl_y, right_w, lblh, TRUE);
    MoveWindow(g_preview, right_x, prev_lbl_y + lblh + 2,
               right_w, body_bot - (prev_lbl_y + lblh + 2), TRUE);

    /* status */
    MoveWindow(g_status,  pad,            H - status_h, W / 2,     status_h - 4, TRUE);
    MoveWindow(g_status2, W - pad - 240,  H - status_h, 240,       status_h - 4, TRUE);
}

static HWND mk_list(HWND hwnd, int id, HINSTANCE inst)
{
    HWND h = CreateWindow(WC_LISTVIEW, "",
        WS_CHILD | WS_VISIBLE | WS_BORDER | LVS_REPORT | LVS_SINGLESEL,
        0, 0, 10, 10, hwnd, (HMENU)(LONG_PTR)id, inst, NULL);
    ListView_SetExtendedListViewStyle(h, LVS_EX_FULLROWSELECT | LVS_EX_GRIDLINES);
    return h;
}

static void add_col(HWND list, int i, const char *name, int cx)
{
    LVCOLUMN col;
    memset(&col, 0, sizeof(col));
    col.mask = LVCF_TEXT | LVCF_WIDTH;
    col.pszText = (char *)name;
    col.cx = cx;
    ListView_InsertColumn(list, i, &col);
}

static HWND mk_label(HWND hwnd, int id, const char *text, HINSTANCE inst)
{
    return CreateWindow("STATIC", text, WS_CHILD | WS_VISIBLE | SS_LEFTNOWORDWRAP,
                        0, 0, 10, 10, hwnd, (HMENU)(LONG_PTR)id, inst, NULL);
}

static void update_score_arrow(void)
{
    HWND header = ListView_GetHeader(g_reslist);
    HDITEM item = {0};
    item.mask = HDI_FORMAT;
    if (Header_GetItem(header, SCORE_COLUMN, &item)) {
        item.fmt &= ~(HDF_SORTUP | HDF_SORTDOWN);
        item.fmt |= score_ascending ? HDF_SORTUP : HDF_SORTDOWN;
        Header_SetItem(header, SCORE_COLUMN, &item);
    }
}

static void create_controls(HWND hwnd)
{
    HINSTANCE inst = (HINSTANCE)GetWindowLongPtr(hwnd, GWLP_HINSTANCE);

    g_search = CreateWindow("EDIT", "",
        WS_CHILD | WS_VISIBLE | WS_BORDER | ES_AUTOHSCROLL,
        0, 0, 10, 10, hwnd, (HMENU)ID_SEARCHBOX, inst, NULL);

    SendMessageW(g_search, EM_SETCUEBANNER, TRUE, (LPARAM)L"Enter your search query here");

    g_mode = CreateWindow("COMBOBOX", "",
        WS_CHILD | WS_VISIBLE | CBS_DROPDOWNLIST | WS_VSCROLL,
        0, 0, 10, 200, hwnd, (HMENU)ID_MODE, inst, NULL);
    SendMessage(g_mode, CB_ADDSTRING, 0, (LPARAM)"Any (OR)");
    SendMessage(g_mode, CB_ADDSTRING, 0, (LPARAM)"All (AND)");
    SendMessage(g_mode, CB_SETCURSEL, 0, 0);

    CreateWindow("BUTTON", "Search", WS_CHILD | WS_VISIBLE | BS_DEFPUSHBUTTON,
        0, 0, 10, 10, hwnd, (HMENU)ID_SEARCHBTN, inst, NULL);
    CreateWindow("BUTTON", "Clear", WS_CHILD | WS_VISIBLE,
        0, 0, 10, 10, hwnd, (HMENU)ID_CLEARBTN, inst, NULL);
    CreateWindow("BUTTON", "Benchmark", WS_CHILD | WS_VISIBLE,
        0, 0, 10, 10, hwnd, (HMENU)ID_BENCHBTN, inst, NULL);

    limit_box = CreateWindow("COMBOBOX", "", WS_CHILD | WS_VISIBLE | CBS_DROPDOWNLIST,
        0, 0, 76, 120, hwnd, (HMENU)ID_LIMIT, inst, NULL);
    SendMessage(limit_box, CB_ADDSTRING, 0, (LPARAM)"Top 5");
    SendMessage(limit_box, CB_ADDSTRING, 0, (LPARAM)"Top 10");
    SendMessage(limit_box, CB_ADDSTRING, 0, (LPARAM)"All");
    SendMessage(limit_box, CB_SETCURSEL, 0, 0);
    CreateWindow("BUTTON", "Batch...", WS_CHILD | WS_VISIBLE,
        0, 0, 10, 10, hwnd, (HMENU)ID_BATCH, inst, NULL);
    save_button = CreateWindow("BUTTON", "Save Report", WS_CHILD | WS_VISIBLE | WS_DISABLED,
        0, 0, 10, 10, hwnd, (HMENU)ID_SAVE, inst, NULL);
    g_doclbl = mk_label(hwnd, ID_DOCLBL, "DOCUMENTS", inst);
    g_reslbl = mk_label(hwnd, ID_RESLBL, "RESULTS   -   0 matches", inst);
    g_prevlbl = mk_label(hwnd, ID_PREVLBL, "PREVIEW", inst);

    g_doclist = mk_list(hwnd, ID_DOCLIST, inst);
    add_col(g_doclist, 0, "ID", 50);
    add_col(g_doclist, 1, "Document", 150);
    add_col(g_doclist, 2, "Size", 70);

    g_reslist = mk_list(hwnd, ID_RESLIST, inst);
    add_col(g_reslist, 0, "#", 35);
    add_col(g_reslist, 1, "ID", 50);
    add_col(g_reslist, 2, "Document", 170);
    add_col(g_reslist, 3, "Hits", 55);
    add_col(g_reslist, SCORE_COLUMN, "Score", 80);
    update_score_arrow();
    add_col(g_reslist, 5, "Matched", 160);

    g_preview = CreateWindow("EDIT", "",
        WS_CHILD | WS_VISIBLE | WS_BORDER | WS_VSCROLL |
        ES_MULTILINE | ES_READONLY | ES_AUTOVSCROLL,
        0, 0, 10, 10, hwnd, (HMENU)ID_PREVIEW, inst, NULL);

    g_status  = mk_label(hwnd, ID_STATUS,  "Loading...", inst);
    g_status2 = mk_label(hwnd, ID_STATUS2, "", inst);
}

static LRESULT CALLBACK WndProc(HWND hwnd, UINT msg, WPARAM wParam, LPARAM lParam)
{
    switch (msg)
    {
        case WM_CREATE:
            create_controls(hwnd);
            load_everything();
            do_layout(hwnd);
            return 0;

        case WM_SIZE:
            do_layout(hwnd);
            return 0;

        case WM_COMMAND:
            if (LOWORD(wParam) == ID_SEARCHBTN) do_search();
            else if (LOWORD(wParam) == ID_BATCH) batch_dialog(hwnd);
            else if (LOWORD(wParam) == ID_LIMIT && HIWORD(wParam) == CBN_SELCHANGE && g_last_words)
                show_sorted_results();
            else if (LOWORD(wParam) == ID_SAVE) save_report(hwnd);
            else if (LOWORD(wParam) == ID_CLEARBTN) do_clear();
            else if (LOWORD(wParam) == ID_BENCHBTN) do_benchmark();
            return 0;

        case WM_NOTIFY:
        {
            LPNMHDR nh = (LPNMHDR)lParam;
            if (nh->idFrom == ID_RESLIST && nh->code == LVN_COLUMNCLICK &&
                ((NMLISTVIEW *)lParam)->iSubItem == SCORE_COLUMN) {
                score_ascending = !score_ascending;
                update_score_arrow();
                if (g_last_words) show_sorted_results();
                return 0;
            }
            if (nh->code == LVN_ITEMCHANGED)
            {
                NMLISTVIEW *nv = (NMLISTVIEW *)lParam;
                if (nv->uNewState & LVIS_SELECTED)
                {
                    if (nh->idFrom == ID_RESLIST &&
                        nv->iItem >= 0 && (size_t)nv->iItem < g_result_count)
                        preview_doc(g_rank_pos[nv->iItem], 1);
                    else if (nh->idFrom == ID_DOCLIST)
                        preview_doc(nv->iItem, 0);   /* doc list row == collection index */
                }
            }
            return 0;
        }

        case WM_DESTROY:
            free_index(&g_idx);
            free_collection(&g_col);
            free(g_id2idx);
            free(g_hits);
            free(g_scores);
            free(g_rank_pos);
            PostQuitMessage(0);
            return 0;
    }
    return DefWindowProc(hwnd, msg, wParam, lParam);
}

int WINAPI WinMain(HINSTANCE hInstance, HINSTANCE hPrev, LPSTR cmdLine, int nShow)
{
    (void)hPrev; (void)cmdLine;

    INITCOMMONCONTROLSEX icc;
    icc.dwSize = sizeof(icc);
    icc.dwICC  = ICC_LISTVIEW_CLASSES;
    InitCommonControlsEx(&icc);

    const char *cls = "SearchEngineGUI";
    WNDCLASS wc;
    memset(&wc, 0, sizeof(wc));
    wc.lpfnWndProc   = WndProc;
    wc.hInstance     = hInstance;
    wc.lpszClassName = cls;
    wc.hCursor       = LoadCursor(NULL, IDC_ARROW);
    wc.hbrBackground = (HBRUSH)(COLOR_WINDOW + 1);
    RegisterClass(&wc);

    HWND hwnd = CreateWindow(cls, "Document Search Engine",
        WS_OVERLAPPEDWINDOW, CW_USEDEFAULT, CW_USEDEFAULT, 1000, 620,
        NULL, NULL, hInstance, NULL);
    if (hwnd == NULL) return 1;

    ShowWindow(hwnd, nShow);
    UpdateWindow(hwnd);

    MSG m;
    while (GetMessage(&m, NULL, 0, 0) > 0)
    {
        TranslateMessage(&m);
        DispatchMessage(&m);
    }
    return (int)m.wParam;
}
