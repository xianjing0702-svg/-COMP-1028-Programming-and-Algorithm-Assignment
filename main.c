#include <stdio.h>
#include <time.h>
#include <stdlib.h>
#include "index.h"
#include "document.h"
#include "search.h"

char* take_user_input();
static size_t sort_matching_scores(SearchDocData data[], size_t count, int ascending);

int main(void){
    Collection collection;
    init_collection(&collection);
    if (!load_collection(&collection,"manifest.txt","documents")) return 1;
    printf("Enter search query: ");
    fflush(stdout);
    char *input = take_user_input();
    int select = 0;
    do{
        printf("1.Inverted Index\n");
        printf("2.Linear Search\n");
        printf("3.Inverted Index & Linear Search\n");
        printf("Select which search method:\n");
        scanf("%d",&select);
        if(select < 1 || select > 3)
            printf("Invalid Input.\n\n");
    }while(select < 1 || select > 3);

    int order = 1;
    printf("Sort scores: 1. Highest first  2. Lowest first\n");
    fflush(stdout);
    if (scanf("%d", &order) != 1) order = 1;
    clock_t start, end;

    // Initialize index
    InvertedIndex index;
    init_index(&index);
    if(!build_index(&index,&collection)){
        fprintf(stderr,"Failed to build inverted index\n");
        return 1;
    }

    // Initialize linear search
    SearchDocData doc_data[collection.count];
    SearchInpData inp_data;
    if(!(load_documents_linear_search(&collection,doc_data) && load_userinput_linear_search(input,&inp_data,&index,collection.count))){
        fprintf(stderr,"Failed to build linear search\n");
        return 1;
    }

    for (int method = 1; method <= 2; method++) {
        if (select != 3 && select != method) continue;
        start = clock();
        // Each posting gives the stored frequency for one matching document.
        if (method == 1) {
            for (size_t j = 0; j < inp_data.tokens.count; j++) {
                if (!inp_data.weight[j]) continue;
                const IndexEntry *entry = lookup_term(&index, inp_data.tokens.tokens[j]);
                for (size_t p = 0; p < entry->document_count; p++) {
                    const Document *doc = get_document(&collection, entry->document_ids[p]);
                    if (doc) doc_data[doc - collection.documents].score +=
                        term_score(entry->frequencies[p], inp_data.weight[j]);
                }
            }
        } else {
            linear_search(doc_data, &inp_data, collection.count);
        }
        end = clock();
        printf("%s search (%.6f s)\n", method == 1 ? "Indexed" : "Linear",
               (double)(end - start) / CLOCKS_PER_SEC);
        size_t matches = sort_matching_scores(doc_data, collection.count, order == 2);
        if (!matches) puts("No matching documents.");
        for (size_t i = 0; i < matches && i < 5; i++)
            printf("id: %d, score: %d\n", doc_data[i].document->id, doc_data[i].score);
    }
    free(input);
    clean_linear_search_data(&collection,doc_data,&inp_data);
    free_collection(&collection);
    free_index(&index);
    return 0;
}

char* take_user_input(){
    int capacity = 16;
    int length = 0;

    char *buffer = malloc(capacity * sizeof(char)); // free memory when finish use

    if(!buffer){
        return NULL;
    }

    int ch;

    while((ch = getchar()) != '\n' && ch != EOF){
        if(length + 1 >= capacity){
            capacity *= 2;
            char *newBuffer = realloc(buffer, capacity * sizeof(char));

            if(!newBuffer){
                free(buffer);
                return NULL;
            }
            
            buffer = newBuffer;
        }
        buffer[length++] = ch;
    }

    buffer[length] = '\0';

    return buffer;
}

static size_t sort_matching_scores(SearchDocData data[], size_t count, int ascending)
{
    // Move positive scores to the front so unmatched documents never enter the sort.
    size_t matches = 0;
    for (size_t i = 0; i < count; i++) {
        if (data[i].score <= 0) continue;
        SearchDocData temp = data[matches];
        data[matches++] = data[i];
        data[i] = temp;
    }
    // Insertion sort uses the requested score order and breaks ties by ascending ID.
    for (size_t i = 1; i < matches; i++) {
        SearchDocData current = data[i];
        size_t j = i;
        while (j > 0) {
            SearchDocData *prev = &data[j - 1];
            int move = ascending ? prev->score > current.score : prev->score < current.score;
            if (!move && !(prev->score == current.score && prev->document->id > current.document->id)) break;
            data[j] = *prev;
            j--;
        }
        data[j] = current;
    }
    return matches;
}
