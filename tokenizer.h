// tokenizer.h - Text tokenization and term count functions

#ifndef TOKENIZER_H
#define TOKENIZER_H

#include <stddef.h>
#include "document.h"


typedef struct {
    char **tokens;      
    size_t count;       
    size_t capacity;    
} TokenList;


void init_token_list(TokenList *list);


void free_token_list(TokenList *list);


int tokenize_text(const char *text, TokenList *list);


int process_document(Document *document);


int process_collection(Collection *collection);


#endif
