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

/* ------------------------------------------------------------------------- */
/* Global state                                                               */
/* ------------------------------------------------------------------------- */
static HINSTANCE g_hinst;
static HWND g_hwnd;
static int g_dpi = 96;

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
/* Window procedure                                                           */
/* ------------------------------------------------------------------------- */
static LRESULT CALLBACK window_proc(HWND hwnd, UINT message, WPARAM wparam, LPARAM lparam)
{
    switch (message)
    {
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

    memset(&window_class, 0, sizeof(window_class));
    window_class.cbSize = sizeof(window_class);
    window_class.style = CS_HREDRAW | CS_VREDRAW;
    window_class.lpfnWndProc = window_proc;
    window_class.hInstance = instance;
    window_class.hIcon = LoadIconW(NULL, IDI_APPLICATION);
    window_class.hIconSm = window_class.hIcon;
    window_class.hCursor = LoadCursorW(NULL, IDC_ARROW);
    window_class.hbrBackground = (HBRUSH)(COLOR_WINDOW + 1);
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
