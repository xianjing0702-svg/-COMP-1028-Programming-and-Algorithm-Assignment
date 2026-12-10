#include "index.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>


static int find_term(const InvertedIndex *index, const char *term)
{
    for (size_t i = 0; i < index->count; i++)
    {
        if (strcmp(index->entries[i].term, term) == 0)
        {
            return (int)i;
        }
    }
    return -1;
}

// Split a query into distinct lowercase alphanumeric words. Returns the count.
static int split_query(const char *query, char words[][64], int max)
{
    int count = 0;
    size_t pos = 0;
    char buffer[64];

    for (size_t i = 0; ; i++)
    {
        unsigned char ch = (unsigned char)query[i];
        if (isalnum(ch))
        {
            if (pos < 63)
            {
                buffer[pos++] = (char)tolower(ch);
            }
        }
        else
        {
            if (pos > 0)
            {
                buffer[pos] = '\0';
                int dup = 0;
                for (int k = 0; k < count; k++)
                {
                    if (strcmp(words[k], buffer) == 0) { dup = 1; break; }
                }
                if (!dup && count < max)
                {
                    strcpy(words[count++], buffer);
                }
                pos = 0;
            }
            if (ch == '\0') break;
        }
    }
    return count;
}

static int add_document_id(IndexEntry *entry, int document_id) 
{
    for (size_t i = 0; i < entry->document_count; i++) 
    {
        if (entry->document_ids[i] == document_id) 
        {
            return 1;
        }
    }

    if (entry->document_count == entry->document_capacity) 
    {
        size_t new_capacity = (entry->document_capacity == 0) ? 4 : entry->document_capacity * 2;
        int *new_ids = realloc(entry->document_ids, new_capacity * sizeof(int));
        if (new_ids == NULL) 
        {
            return 0;
        }
        entry->document_ids = new_ids;
        entry->document_capacity = new_capacity;
    }

    entry->document_ids[entry->document_count] = document_id;
    entry->document_count++;
    return 1;
}


static int add_term(InvertedIndex *index, const char *term, int document_id) 
{
    int position = find_term(index, term);
    if (position >= 0) 
    {
        return add_document_id(&index->entries[position], document_id);
    }


    if (index->count == index->capacity) 
    {
        size_t new_capacity = (index->capacity == 0) ? 16 : index->capacity * 2;
        IndexEntry *new_entries = realloc(index->entries, new_capacity * sizeof(IndexEntry));
        if (new_entries == NULL) 
        {
            return 0;
        }
        index->entries = new_entries;
        index->capacity = new_capacity;
    }

    IndexEntry *entry = &index->entries[index->count];
    entry->term = malloc(strlen(term) + 1);
    if (entry->term == NULL) 
    {
        return 0;
    }
    strcpy(entry->term, term);

    entry->document_ids = NULL;
    entry->document_count = 0;
    entry->document_capacity = 0;

    if (!add_document_id(entry, document_id)) 
    {
        free(entry->term);
        entry->term = NULL;
        return 0;
    }

    index->count++;
    return 1;
}

void init_index(InvertedIndex *index) 
{
    if (index == NULL) 
    {
        return;
    }
    index->entries = NULL;
    index->count = 0;
    index->capacity = 0;
}

int build_index(InvertedIndex *index, const Collection *collection) 
{
    if (index == NULL || collection == NULL) 
    {
        return 0;
    }

    for (size_t i = 0; i < collection->count; i++) 
    {
        const Document *doc = &collection->documents[i];
        if (doc->text == NULL) 
        {
            continue;
        }

        size_t length = strlen(doc->text);
        char *text_copy = malloc(length + 1);
        if (text_copy == NULL) 
        {
            return 0;
        }
        strcpy(text_copy, doc->text);

      
        size_t start = 0;
        for (size_t j = 0; j <= length; j++) 
        {
            unsigned char ch = (unsigned char)text_copy[j];
            if (isalnum(ch)) 
            {
                text_copy[j] = (char)tolower(ch);
            } else 
            {
                if (j > start)
                {
                    char saved_char = text_copy[j];
                    text_copy[j] = '\0';

                    if (!add_term(index, text_copy + start, doc->id)) 
                    {
                        free(text_copy);
                        return 0;
                    }

                    text_copy[j] = saved_char;
                }
                start = j + 1;
            }
        }

        free(text_copy);
    }

    return 1;
}

void search_index(const InvertedIndex *index, const char *query) 
{
    if (index == NULL || query == NULL || query[0] == '\0') 
    {
        printf("Invalid search query.\n");
        return;
    }

    size_t length = strlen(query);
    char *normalized_query = malloc(length + 1);
    if (normalized_query == NULL) 
    {
        printf("Memory allocation failed.\n");
        return;
    }

    size_t position = 0;
    for (size_t i = 0; i < length; i++)
     {
        unsigned char ch = (unsigned char)query[i];
        if (isalnum(ch)) 
        {
            normalized_query[position++] = (char)tolower(ch);
        }
    }
    normalized_query[position] = '\0';

    if (position == 0) 
    {
        printf("No valid search term.\n");
        free(normalized_query);
        return;
    }

    int term_position = find_term(index, normalized_query);
    if (term_position < 0) 
    {
        printf("No documents found for '%s'.\n", normalized_query);
        free(normalized_query);
        return;
    }

    const IndexEntry *entry = &index->entries[term_position];
    printf("Documents containing '%s':\n", normalized_query);
    for (size_t i = 0; i < entry->document_count; i++) 
    {
        printf("Document ID: %d\n", entry->document_ids[i]);
    }

    free(normalized_query);
}

void search_two(const InvertedIndex *index, const char *query)
{
    if (index == NULL || query == NULL)
    {
        printf("Invalid search query.\n");
        return;
    }

    // Split the query into at most two normalized (lowercase, alphanumeric) words
    char word1[256];
    char word2[256];
    char *words[2];
    words[0] = word1;
    words[1] = word2;
    word1[0] = '\0';
    word2[0] = '\0';

    char buffer[256];
    size_t pos = 0;
    size_t w = 0;

    for (size_t i = 0; ; i++)
    {
        unsigned char ch = (unsigned char)query[i];
        if (isalnum(ch))
        {
            if (pos < 255)
            {
                buffer[pos++] = (char)tolower(ch);
            }
        }
        else
        {
            if (pos > 0)
            {
                buffer[pos] = '\0';
                if (w < 2)
                {
                    strcpy(words[w], buffer);
                    w++;
                }
                pos = 0;
            }
            if (ch == '\0')
            {
                break;
            }
        }
    }

    if (word1[0] == '\0' || word2[0] == '\0')
    {
        printf("Please enter two words to search.\n");
        return;
    }

    int p1 = find_term(index, word1);
    int p2 = find_term(index, word2);

    if (p1 < 0 || p2 < 0)
    {
        printf("No documents contain both '%s' and '%s'.\n", word1, word2);
        return;
    }

    // Keep only documents that appear in BOTH posting lists
    const IndexEntry *e1 = &index->entries[p1];
    const IndexEntry *e2 = &index->entries[p2];

    printf("Documents containing both '%s' and '%s':\n", word1, word2);

    int found = 0;
    for (size_t i = 0; i < e1->document_count; i++)
    {
        for (size_t j = 0; j < e2->document_count; j++)
        {
            if (e1->document_ids[i] == e2->document_ids[j])
            {
                printf("Document ID: %d\n", e1->document_ids[i]);
                found = 1;
                break;
            }
        }
    }

    if (!found)
    {
        printf("No documents contain both '%s' and '%s'.\n", word1, word2);
    }
}

void search_or(const InvertedIndex *index, const char *query)
{
    if (index == NULL || query == NULL)
    {
        printf("Invalid search query.\n");
        return;
    }

    char words[16][64];
    int nwords = split_query(query, words, 16);

    if (nwords == 0)
    {
        printf("Please enter at least one word to search.\n");
        return;
    }

    // Union of the posting lists: collect each matching document id once
    int *seen = NULL;
    size_t seen_count = 0;
    size_t seen_capacity = 0;

    for (int w = 0; w < nwords; w++)
    {
        int e = find_term(index, words[w]);
        if (e < 0)
        {
            continue;
        }

        const IndexEntry *entry = &index->entries[e];
        for (size_t d = 0; d < entry->document_count; d++)
        {
            int id = entry->document_ids[d];

            int dup = 0;
            for (size_t s = 0; s < seen_count; s++)
            {
                if (seen[s] == id) { dup = 1; break; }
            }
            if (dup)
            {
                continue;
            }

            if (seen_count == seen_capacity)
            {
                size_t new_capacity = (seen_capacity == 0) ? 16 : seen_capacity * 2;
                int *tmp = realloc(seen, new_capacity * sizeof(int));
                if (tmp == NULL)
                {
                    free(seen);
                    printf("Memory allocation failed.\n");
                    return;
                }
                seen = tmp;
                seen_capacity = new_capacity;
            }
            seen[seen_count++] = id;
        }
    }

    if (seen_count == 0)
    {
        printf("No documents found for your query.\n");
        free(seen);
        return;
    }

    printf("Documents containing any of the query words:\n");
    for (size_t s = 0; s < seen_count; s++)
    {
        printf("Document ID: %d\n", seen[s]);
    }

    free(seen);
}

void free_index(InvertedIndex *index)
{
    if (index == NULL)
    {
        return;
    }

    for (size_t i = 0; i < index->count; i++) 
    {
        free(index->entries[i].term);
        free(index->entries[i].document_ids);
    }
    free(index->entries);

    index->entries = NULL;
    index->count = 0;
    index->capacity = 0;
}
