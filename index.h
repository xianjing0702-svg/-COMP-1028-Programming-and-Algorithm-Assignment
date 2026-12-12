

#ifndef INDEX_H
#define INDEX_H

#include <stddef.h>
#include "document.h"


typedef struct 
{
    char *term;                 
    int *frequencies;
    int *document_ids;         
    size_t document_count;      
    size_t document_capacity;   
} IndexEntry;


typedef struct 
{
    IndexEntry *entries;        
    size_t count;               
    size_t capacity;            
} InvertedIndex;


void init_index(InvertedIndex *index);


int build_index(InvertedIndex *index, const Collection *collection);


const IndexEntry *lookup_term(const InvertedIndex *index, const char *term);
int term_weight(size_t documents, size_t document_frequency);
int term_score(int frequency, int weight);


// Search for documents that contain BOTH words in the query (two-word AND search)
void search_two(const InvertedIndex *index, const char *query);


// Search for documents that contain ANY of the query words (Boolean OR search)
void search_or(const InvertedIndex *index, const char *query);


void free_index(InvertedIndex *index);

#endif
