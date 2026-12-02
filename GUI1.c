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

/* ------------------------------------------------------------------------- */
/* Global state                                                               */
/* ------------------------------------------------------------------------- */
static HINSTANCE g_hinst;
static HWND g_hwnd;
static int g_dpi = 96;

/* ------------------------------------------------------------------------- */
/* Window procedure                                                           */
/* ------------------------------------------------------------------------- */
static LRESULT CALLBACK window_proc(HWND hwnd, UINT message, WPARAM wparam, LPARAM lparam)
{
    switch (message)
    {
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
        120, 80, 1100, 720, NULL, NULL, instance, NULL);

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
