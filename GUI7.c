/* ========================================================================== */
/* GUI.c - stage 1: open a window                                             */
/*                                                                            */
/* COMP1028 Programming assignment - document search engine front-end.       */
/* This file grows one or two functions at a time; every stage compiles.      */
/* ========================================================================== */

#define UNICODE
#define _UNICODE
#define WIN32_LEAN_AND_MEAN

#include <windows.h>
#include <commctrl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <wchar.h>

#define APP_CLASS  L"Comp1028DocumentSearch"
#define APP_TITLE  L"Document Search  -  COMP1028"

#define IDM_EXIT   40001
#define IDM_FOCUS  40002
#define IDM_BENCH  40003
#define IDM_ABOUT  40004

#define IDC_DOC_LIST     1006
#define IDC_DOC_LABEL    1010
#define IDC_STATUS       1012

/* ------------------------------------------------------------------------- */
/* Global state                                                               */
/* ------------------------------------------------------------------------- */
static HINSTANCE g_hinst;
static HWND g_hwnd;
static HWND g_status;
static HWND g_doc_list;
static HWND g_doc_label;
static HIMAGELIST g_row_images;

static HFONT g_font_ui;
static HFONT g_font_bold;
static HFONT g_font_label;
static HFONT g_font_search;
static HFONT g_font_preview;
static HBRUSH g_bg_brush;
static HBRUSH g_white_brush;

static int g_dpi = 96;

/* Defined after the controls they operate on. */
static void layout(HWND hwnd);
static void set_status(const wchar_t *text);

/* ------------------------------------------------------------------------- */
/* Small helpers                                                              */
/* ------------------------------------------------------------------------- */
static int scale(int value)
{
    return MulDiv(value, g_dpi, 96);
}

static HFONT make_font(int points, int weight, const wchar_t *face)
{
    HFONT font = CreateFontW(
        -MulDiv(points, g_dpi, 72), 0, 0, 0, weight, FALSE, FALSE, FALSE,
        DEFAULT_CHARSET, OUT_DEFAULT_PRECIS, CLIP_DEFAULT_PRECIS,
        CLEARTYPE_QUALITY, DEFAULT_PITCH | FF_DONTCARE, face);

    return font;
}

static void group_number(long long value, wchar_t *out, size_t capacity)
{
    wchar_t digits[32];
    int count = 0;
    int negative = 0;
    unsigned long long v;

    if (capacity == 0)
    {
        return;
    }

    if (value < 0)
    {
        negative = 1;
        v = (unsigned long long)(-(value + 1)) + 1ULL;
    }
    else
    {
        v = (unsigned long long)value;
    }

    do
    {
        digits[count++] = (wchar_t)(L'0' + (int)(v % 10));
        v /= 10;
    } while (v != 0 && count < 31);

    {
        size_t o = 0;
        int i;

        if (negative && o + 1 < capacity)
        {
            out[o++] = L'-';
        }

        for (i = count - 1; i >= 0; i--)
        {
            if (o + 1 >= capacity)
            {
                break;
            }
            out[o++] = digits[i];
            if (i > 0 && (i % 3) == 0 && o + 1 < capacity)
            {
                out[o++] = L',';
            }
        }
        out[o] = L'\0';
    }
}

static void format_bytes(long long bytes, wchar_t *out, size_t capacity)
{
    double kb = 1024.0;
    double mb = 1024.0 * 1024.0;

    if ((double)bytes >= mb)
    {
        swprintf(out, capacity, L"%.1f MB", (double)bytes / mb);
    }
    else if ((double)bytes >= kb)
    {
        swprintf(out, capacity, L"%.1f KB", (double)bytes / kb);
    }
    else
    {
        swprintf(out, capacity, L"%lld B", bytes);
    }
}

/* ------------------------------------------------------------------------- */
/* Menu                                                                       */
/* ------------------------------------------------------------------------- */
static HMENU create_menu(void)
{
    HMENU menu = CreateMenu();
    HMENU file_menu = CreatePopupMenu();
    HMENU help_menu = CreatePopupMenu();

    AppendMenuW(file_menu, MF_STRING, IDM_EXIT, L"E&xit");
    AppendMenuW(menu, MF_POPUP, (UINT_PTR)file_menu, L"&File");

    AppendMenuW(help_menu, MF_STRING, IDM_ABOUT, L"&About");
    AppendMenuW(menu, MF_POPUP, (UINT_PTR)help_menu, L"&Help");

    return menu;
}

static void use_executable_directory(void)
{
    wchar_t path[MAX_PATH];
    DWORD length = GetModuleFileNameW(NULL, path, MAX_PATH);

    if (length > 0 && length < MAX_PATH)
    {
        wchar_t *slash = wcsrchr(path, L'\\');
        if (slash != NULL)
        {
            *slash = L'\0';
            SetCurrentDirectoryW(path);
        }
    }
}

/* ------------------------------------------------------------------------- */
/* Fonts and brushes                                                          */
/* ------------------------------------------------------------------------- */
static void create_resources(void)
{
    g_font_ui = make_font(9, FW_NORMAL, L"Segoe UI");
    g_font_bold = make_font(9, FW_SEMIBOLD, L"Segoe UI");
    g_font_label = make_font(8, FW_SEMIBOLD, L"Segoe UI");
    g_font_search = make_font(10, FW_NORMAL, L"Segoe UI");
    g_font_preview = make_font(9, FW_NORMAL, L"Consolas");

    if (g_font_ui == NULL) g_font_ui = (HFONT)GetStockObject(DEFAULT_GUI_FONT);
    if (g_font_bold == NULL) g_font_bold = g_font_ui;
    if (g_font_label == NULL) g_font_label = g_font_ui;
    if (g_font_search == NULL) g_font_search = g_font_ui;
    if (g_font_preview == NULL) g_font_preview = g_font_ui;

    g_bg_brush = CreateSolidBrush(RGB(246, 247, 249));
    g_white_brush = CreateSolidBrush(RGB(255, 255, 255));
}

/* ------------------------------------------------------------------------- */
/* Lists                                                                      */
/* ------------------------------------------------------------------------- */
static HWND create_list(HWND parent, int id)
{
    HWND list = CreateWindowExW(
        WS_EX_CLIENTEDGE, WC_LISTVIEWW, L"",
        WS_CHILD | WS_VISIBLE | WS_TABSTOP | LVS_REPORT | LVS_SINGLESEL |
            LVS_SHOWSELALWAYS,
        0, 0, 10, 10, parent, (HMENU)(INT_PTR)id, g_hinst, NULL);

    SendMessageW(list, WM_SETFONT, (WPARAM)g_font_ui, TRUE);
    SendMessageW(list, LVM_SETEXTENDEDLISTVIEWSTYLE, 0,
                 LVS_EX_FULLROWSELECT | LVS_EX_DOUBLEBUFFER | LVS_EX_LABELTIP);

    if (g_row_images != NULL)
    {
        SendMessageW(list, LVM_SETIMAGELIST, LVSIL_SMALL, (LPARAM)g_row_images);
    }
    return list;
}

static void add_column(HWND list, int index, const wchar_t *text, int width)
{
    LVCOLUMNW column;

    memset(&column, 0, sizeof(column));
    column.mask = LVCF_TEXT | LVCF_WIDTH | LVCF_FMT;
    column.fmt = LVCFMT_LEFT;
    column.pszText = (LPWSTR)text;
    column.cx = width;
    ListView_InsertColumn(list, index, &column);
}

/* ------------------------------------------------------------------------- */
/* Child controls                                                             */
/* ------------------------------------------------------------------------- */
static void create_controls(HWND hwnd)
{
    g_status = CreateWindowExW(
        0, STATUSCLASSNAMEW, L"",
        WS_CHILD | WS_VISIBLE | SBARS_SIZEGRIP,
        0, 0, 0, 0, hwnd, (HMENU)(INT_PTR)IDC_STATUS, g_hinst, NULL);
    SendMessageW(g_status, WM_SETFONT, (WPARAM)g_font_ui, TRUE);
    SendMessageW(g_status, SB_SETMINHEIGHT, scale(26), 0);
    SendMessageW(g_status, WM_SIZE, 0, 0);
    set_status(L"Starting...");

    g_doc_label = CreateWindowExW(
        0, L"STATIC", L"DOCUMENTS",
        WS_CHILD | WS_VISIBLE | SS_LEFT | SS_NOPREFIX,
        0, 0, 10, 10, hwnd, (HMENU)(INT_PTR)IDC_DOC_LABEL, g_hinst, NULL);
    SendMessageW(g_doc_label, WM_SETFONT, (WPARAM)g_font_label, TRUE);

    g_doc_list = create_list(hwnd, IDC_DOC_LIST);
    add_column(g_doc_list, 0, L"ID", scale(56));
    add_column(g_doc_list, 1, L"Document", scale(210));
    add_column(g_doc_list, 2, L"Size", scale(82));
}

/* ------------------------------------------------------------------------- */
/* Layout                                                                     */
/* ------------------------------------------------------------------------- */
static void layout(HWND hwnd)
{
    RECT client;
    int parts[3];

    GetClientRect(hwnd, &client);

    if (g_status == NULL)
    {
        return;
    }

    SendMessageW(g_status, WM_SIZE, 0, 0);

    parts[0] = client.right - scale(430);
    parts[1] = client.right - scale(215);
    parts[2] = -1;
    SendMessageW(g_status, SB_SETPARTS, 3, (LPARAM)parts);

    if (g_doc_list == NULL)
    {
        return;
    }

    {
        int margin = scale(16);
        int lists_top = margin + scale(32) + scale(14) + scale(20);
        int left_width = client.right * 28 / 100;

        if (left_width < scale(280)) left_width = scale(280);
        if (left_width > scale(360)) left_width = scale(360);

        MoveWindow(g_doc_label, margin, lists_top - scale(20), scale(260), scale(18), TRUE);
        MoveWindow(g_doc_list, margin, lists_top, left_width,
                   client.bottom - lists_top - scale(30), TRUE);
        ListView_SetColumnWidth(g_doc_list, 0, scale(56));
        ListView_SetColumnWidth(g_doc_list, 1, left_width - scale(146));
        ListView_SetColumnWidth(g_doc_list, 2, scale(82));
    }
}

static void set_status(const wchar_t *text)
{
    if (g_status != NULL)
    {
        SendMessageW(g_status, SB_SETTEXTW, 0, (LPARAM)text);
    }
}

/* ------------------------------------------------------------------------- */
/* Window procedure                                                           */
/* ------------------------------------------------------------------------- */
static LRESULT CALLBACK window_proc(HWND hwnd, UINT message, WPARAM wparam, LPARAM lparam)
{
    switch (message)
    {
    case WM_CREATE:
        g_hwnd = hwnd;
        create_controls(hwnd);
        return 0;

    case WM_SIZE:
        layout(hwnd);
        return 0;

    case WM_COMMAND:
        switch (LOWORD(wparam))
        {
        case IDM_ABOUT:
            MessageBoxW(hwnd,
                        L"Document Search  -  COMP1028\n\n"
                        L"A Win32 GUI front-end for the C document search engine.",
                        L"About", MB_OK | MB_ICONINFORMATION);
            return 0;
        case IDM_EXIT:
            SendMessageW(hwnd, WM_CLOSE, 0, 0);
            return 0;
        }
        return 0;

    case WM_DESTROY:
        PostQuitMessage(0);
        return 0;
    }

    return DefWindowProcW(hwnd, message, wparam, lparam);
}

/* ------------------------------------------------------------------------- */
/* Entry point                                                                */
/* ------------------------------------------------------------------------- */
int WINAPI WinMain(HINSTANCE instance, HINSTANCE previous, LPSTR command_line, int show)
{
    WNDCLASSEXW window_class;
    MSG message;
    HDC screen;
    INITCOMMONCONTROLSEX common_controls;

    (void)previous;
    (void)command_line;

    g_hinst = instance;

    SetProcessDPIAware();

    screen = GetDC(NULL);
    g_dpi = GetDeviceCaps(screen, LOGPIXELSX);
    ReleaseDC(NULL, screen);
    if (g_dpi <= 0)
    {
        g_dpi = 96;
    }

    use_executable_directory();
    create_resources();

    common_controls.dwSize = sizeof(common_controls);
    common_controls.dwICC = ICC_LISTVIEW_CLASSES | ICC_STANDARD_CLASSES |
                            ICC_PROGRESS_CLASS | ICC_BAR_CLASSES;
    InitCommonControlsEx(&common_controls);

    memset(&window_class, 0, sizeof(window_class));
    window_class.cbSize = sizeof(window_class);
    window_class.style = CS_HREDRAW | CS_VREDRAW;
    window_class.lpfnWndProc = window_proc;
    window_class.hInstance = instance;
    window_class.hIcon = LoadIconW(NULL, IDI_APPLICATION);
    window_class.hIconSm = window_class.hIcon;
    window_class.hCursor = LoadCursorW(NULL, IDC_ARROW);
    window_class.hbrBackground = g_bg_brush;
    window_class.lpszClassName = APP_CLASS;

    if (!RegisterClassExW(&window_class))
    {
        return 0;
    }

    g_hwnd = CreateWindowExW(
        0, APP_CLASS, APP_TITLE, WS_OVERLAPPEDWINDOW,
        120, 80, 1100, 720, NULL, create_menu(), instance, NULL);

    if (g_hwnd == NULL)
    {
        return 0;
    }

    ShowWindow(g_hwnd, show);
    UpdateWindow(g_hwnd);

    while (GetMessageW(&message, NULL, 0, 0) > 0)
    {
        TranslateMessage(&message);
        DispatchMessageW(&message);
    }

    return (int)message.wParam;
}
