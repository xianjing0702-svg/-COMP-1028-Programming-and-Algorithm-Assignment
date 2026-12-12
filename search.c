#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdbool.h>
#include "search.h"
#include "tokenizer.h"

void compare(SearchDocData *source,SearchInpData *target ){
    if(source == NULL || target == NULL)
        return;
    // Reset each document so a second search cannot inherit the previous score.
    source->score = source->matched = 0;
    for (size_t j = 0; j < target->tokens.count; j++) {
        if (!target->weight[j]) continue;
        int frequency = 0;
        for (size_t i = 0; i < source->tokens.count; i++)
            if (strcmp(source->tokens.tokens[i], target->tokens.tokens[j]) == 0) frequency++;
        // A term contributes one hit, but its frequency and rarity determine its points.
        source->matched += frequency > 0;
        source->score += term_score(frequency, target->weight[j]);
    }
}

bool load_documents_linear_search(const Collection *col, SearchDocData *doc_data){
    if(col == NULL || doc_data == NULL)
        return false;
    for(int i=0 ; i < col->count; i++){
        doc_data[i].document = NULL;
        doc_data[i].matched = 0;
        doc_data[i].score = 0;
        init_token_list(&doc_data[i].tokens);
        const Document *doc = &col->documents[i];
        doc_data[i].document = doc;
        if(!tokenize_text(doc->text,&doc_data[i].tokens)){
            fprintf(stderr,"Error, failed tokenize document id:%d\n",i);
            for (int j = 0; j <= i; j++) free_token_list(&doc_data[j].tokens);
            return false;
        }
    }
    return true;
}

bool load_userinput_linear_search(const char *input, SearchInpData *data, const InvertedIndex *index, size_t count){
    if(input == NULL || data == NULL)
        return false;
    init_token_list(&data->tokens); // free after use
    if(!tokenize_text(input,&data->tokens)){
        free_token_list(&data->tokens);
        return false;
    }
    data->weight = calloc(data->tokens.count, sizeof *data->weight);
    if (data->tokens.count && !data->weight) {
        free_token_list(&data->tokens);
        return false;
    }
    for (size_t j = 0; j < data->tokens.count; j++) {
        const char *term = data->tokens.tokens[j];
        const IndexEntry *entry = lookup_term(index, term);
        if (entry) data->weight[j] = term_weight(count, entry->document_count);
        // Only the first occurrence of a query word keeps its weight.
        for (size_t k = 0; k < j; k++)
            if (strcmp(term, data->tokens.tokens[k]) == 0) data->weight[j] = 0;
    }
    return true;
}

void clean_linear_search_data(const Collection *col, SearchDocData *doc_data, SearchInpData *inp_data){
    if(col == NULL || doc_data == NULL || inp_data == NULL){
        fprintf(stderr,"NULL pointer clean_linear_search\n");
        return;
    }
    for(int i=0; i < col->count; i++){
            free_token_list(&doc_data[i].tokens);
    }
    free(inp_data->weight);
    free_token_list(&inp_data->tokens);
}

bool linear_search(SearchDocData *doc, SearchInpData *inp, size_t index){
    if(doc==NULL || inp == NULL)
        return false;
    for(int i=0; i < index; i++){
        compare(&doc[i],inp);
    }
    return true;
}