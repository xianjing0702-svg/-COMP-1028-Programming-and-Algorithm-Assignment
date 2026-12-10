#include "tokenizer.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>

void init_token_list(TokenList *list) 
{
    if (list == NULL) 
    {
        return;
    }
    list->tokens = NULL;
    list->count = 0;
    list->capacity = 0;
}

void free_token_list(TokenList *list) 
{
    if (list == NULL) 
    {
        return;
    }

    for (size_t i = 0; i < list->count; i++) 
    {
        free(list->tokens[i]);
    }
    free(list->tokens);

    list->tokens = NULL;
    list->count = 0;
    list->capacity = 0;
}


static int add_token(TokenList *list, const char *start, size_t length) 
{
    if (length == 0) 
    {
        return 1;
    }

    char *token = malloc(length + 1);
    if (token == NULL) 
    {
        return 0;
    }

    for (size_t i = 0; i < length; i++) 
    {
        token[i] = (char)tolower((unsigned char)start[i]);
    }
    token[length] = '\0';


    if (list->count == list->capacity) 
    {
        size_t new_capacity = (list->capacity == 0) ? 16 : list->capacity * 2;
        char **new_tokens = realloc(list->tokens, new_capacity * sizeof(char *));
        if (new_tokens == NULL) 
        {
            free(token);
            return 0;
        }
        list->tokens = new_tokens;
        list->capacity = new_capacity;
    }

    list->tokens[list->count] = token;
    list->count++;
    return 1;
}

int tokenize_text(const char *text, TokenList *list) 
{
    if (text == NULL || list == NULL) 
    {
        return 0;
    }

    init_token_list(list);

    const char *current = text;
    while (*current != '\0') 
    {

        while (*current != '\0' && !isalnum((unsigned char)*current)) 
        {
            current++;
        }
        if (*current == '\0') 
        {
            break;
        }

        // Read until end of word
        const char *start = current;
        while (*current != '\0' && isalnum((unsigned char)*current)) 
        {
            current++;
        }

        if (!add_token(list, start, (size_t)(current - start))) 
        {
            free_token_list(list);
            return 0;
        }
    }

    return 1;
}

static long count_unique_tokens(const TokenList *list) 
{
    long unique_count = 0;

    for (size_t i = 0; i < list->count; i++) 
    {
        int found = 0;

        for (size_t j = 0; j < i; j++) 
        {
            if (strcmp(list->tokens[i], list->tokens[j]) == 0) 
            {
                found = 1;
                break;
            }
        }
        if (!found) 
        {
            unique_count++;
        }
    }

    return unique_count;
}

int process_document(Document *document) 
{
    if (document == NULL || document->text == NULL) 
    {
        return 0;
    }

    TokenList list;
    if (!tokenize_text(document->text, &list)) 
    {
        return 0;
    }

    document->total_terms = (long)list.count;
    document->unique_terms = count_unique_tokens(&list);
    free_token_list(&list);
    return 1;
}

int process_collection(Collection *collection) 
{
    if (collection == NULL) 
    {
        return 0;
    }

    for (size_t i = 0; i < collection->count; i++) 
    {
        if (!process_document(&collection->documents[i])) 
        {
            fprintf(stderr, "Failed to process document ID %d\n", collection->documents[i].id);
            return 0;
        }
    }
    return 1;
}
